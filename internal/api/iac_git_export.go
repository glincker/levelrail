package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

const iacExportDefaultPath = "levelrail.yaml"

type iacGitExportBody struct {
	Repo   string `json:"repo"`
	Path   string `json:"path"`
	Base   string `json:"base"`
	Branch string `json:"branch"`
	// DriftOnly reads and compares without writing anything.
	DriftOnly bool   `json:"drift_only"`
	OpenPR    bool   `json:"open_pr"`
	PRTitle   string `json:"pr_title"`
}

// iacGitDrift is the read only comparison of the repository file against live state.
type iacGitDrift struct {
	// State is missing (no file yet), same, differs or unreadable.
	State   string       `json:"state"`
	Summary *iac.Summary `json:"summary,omitempty"`
	Changes []iac.Change `json:"changes,omitempty"`
	Issues  []iac.Issue  `json:"issues,omitempty"`
}

type iacGitExportResponse struct {
	Path     string             `json:"path"`
	Drift    iacGitDrift        `json:"drift"`
	Changed  bool               `json:"changed"`
	Warnings []string           `json:"warnings,omitempty"`
	Content  string             `json:"content,omitempty"`
	Commit   *gitCommitResponse `json:"commit,omitempty"`
}

// handleAppIaCGitExport exports one app as declarative documents, shows how the repository copy differs from live state, and commits the export to a branch as the bot identity.
func (rt *Router) handleAppIaCGitExport(w http.ResponseWriter, r *http.Request) {
	// ref: 7072010ea302
	name := r.PathValue("name")
	body, ok := decodeJSON[iacGitExportBody](w, r, rt.maxBodyBytes(r.Context()))
	if !ok {
		return
	}
	owner, repoName, ok := strings.Cut(strings.TrimSpace(body.Repo), "/")
	if !ok || owner == "" || repoName == "" || strings.Contains(repoName, "/") {
		writeError(w, http.StatusBadRequest, "repo must look like owner/name")
		return
	}
	if body.Path == "" {
		body.Path = iacExportDefaultPath
	}
	repo := gitwriteback.Repo{Owner: owner, Name: repoName}
	// Values never leave the server: every env value becomes a placeholder.
	out, err := iac.Export(r.Context(), rt.iacDoer(r), iac.ExportOptions{App: name})
	if err != nil {
		var se *iac.StatusError
		if errors.As(err, &se) && se.Status >= 400 && se.Status < 500 {
			writeIaCError(w, se.Status, iacStatusCode(se.Status), se.Message, nil)
			return
		}
		rt.internalError(w, "api: iac git export failed", err)
		return
	}
	content := out.Join()
	cred, ok := rt.iacExportCredential(w, r, name, repo, false)
	if !ok {
		return
	}
	existing, err := cred.prov.GetFile(r.Context(), cred.tok, repo, body.Base, body.Path)
	missing := errors.Is(err, gitwriteback.ErrNotFound)
	if err != nil && !missing {
		rt.writebackError(w, "api: iac git export: read failed", err)
		return
	}
	resp := iacGitExportResponse{Path: body.Path, Warnings: out.Warnings, Changed: missing || existing.Content != content}
	resp.Drift = rt.iacGitDrift(r, existing.Content, body.Path, missing)
	if body.DriftOnly || !resp.Changed {
		resp.Content = content
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if cred, ok = rt.iacExportCredential(w, r, name, repo, true); !ok {
		return
	}
	commit, ok := rt.writeAndOpenPR(w, r, repo, gitCommitBody{
		Base: body.Base, Branch: body.Branch,
		Message: "chore: export " + name + " to " + body.Path,
		Changes: []gitwriteback.Change{{Path: body.Path, Content: content}},
		OpenPR:  body.OpenPR, PRTitle: body.PRTitle,
		PRBody: iacExportPRBody(name, resp),
	}, cred)
	if !ok {
		return
	}
	resp.Commit = &commit
	// The scheduled check reads owner/name through the GitHub App, so a team's
	// deploy key for a same-named repository on another host must not aim it.
	if gitHubAppTokenAllowed(r.Context()) || cred.via != "deploy_key" {
		rt.recordIaCExportTarget(r.Context(), name, body)
	}
	writeJSON(w, http.StatusCreated, resp)
}

// iacExportCredential picks the credential one export uses. A team scoped caller
// reaches only the app's own source. On failure it has already written the response.
func (rt *Router) iacExportCredential(w http.ResponseWriter, r *http.Request, app string, repo gitwriteback.Repo, write bool) (gitWriteCredential, bool) {
	var cred gitWriteCredential
	var err error
	ok := true
	if gitHubAppTokenAllowed(r.Context()) {
		cred, err = rt.connectForge(r.Context(), writebackForge{}, repo, write)
	} else {
		cred, ok, err = rt.ownSourceCredential(r, app, repo, write)
	}
	if err != nil {
		rt.writebackError(w, "api: iac git export: connect failed", err)
		return gitWriteCredential{}, false
	}
	if !ok {
		writeError(w, http.StatusForbidden, "you can export only to this app's own git source, with a credential that belongs to it: ask an instance admin for any other repository")
	}
	return cred, ok
}

// ownSourceCredential connects to repo only when it is app's own source, never
// with another app's key. The GitHub App counts only when an instance level
// writer connected the source, since a team can point its source anywhere.
func (rt *Router) ownSourceCredential(r *http.Request, app string, repo gitwriteback.Repo, write bool) (gitWriteCredential, bool, error) {
	ctx := r.Context()
	if rt.gitSources == nil {
		return gitWriteCredential{}, false, nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, app)
	if errors.Is(err, store.ErrGitSourceNotFound) || (err == nil && gs == nil) {
		return gitWriteCredential{}, false, nil
	}
	if err != nil {
		return gitWriteCredential{}, false, err
	}
	same := func(owner, name string) bool {
		return strings.EqualFold(owner, repo.Owner) && strings.EqualFold(name, repo.Name)
	}
	if owner, name, ssh := sshOwnerRepo(gs.RepoURL); ssh {
		if !same(owner, name) {
			return gitWriteCredential{}, false, nil
		}
		prov, ok := rt.sshSourceProvider(ctx, gs.ServiceName, gs.RepoURL)
		return gitWriteCredential{prov: prov, via: "deploy_key"}, ok, nil
	}
	instance, own, ok := rt.repoFixRepo(ctx, gs.RepoURL)
	if !ok || !same(own.Owner, own.Name) {
		return gitWriteCredential{}, false, nil
	}
	if cred, ok, err := rt.repoFixCredential(r, *gs, repoFixTarget{instance: instance, repo: own}, write); ok || err != nil {
		return cred, ok, err
	}
	if gs.ConnectionID != "" || !gs.AppAuth {
		return gitWriteCredential{}, false, nil
	}
	prov, tok, err := rt.writebackConnector().connect(ctx, own.Owner, own.Name, write)
	return gitWriteCredential{prov: prov, tok: tok, via: "github_app"}, err == nil, err
}

// iacGitDrift plans the repository copy against live state without applying it.
func (rt *Router) iacGitDrift(r *http.Request, text, path string, missing bool) iacGitDrift {
	return iacGitDriftWith(r.Context(), rt.iacDoer(r), func(o iac.Options) iac.Options { return rt.belowRootOpts(r, o) }, text, path, missing)
}

// iacGitDriftWith is the request free core, so the scheduled check shares it.
func iacGitDriftWith(ctx context.Context, doer iac.Doer, opts func(iac.Options) iac.Options, text, path string, missing bool) iacGitDrift {
	if missing {
		return iacGitDrift{State: "missing"}
	}
	req := iacRequest{Files: []iacFile{{Name: path, Content: text}}}
	res, o, issues := req.build()
	if len(issues) > 0 {
		return iacGitDrift{State: "unreadable", Issues: issues}
	}
	st, err := iac.Load(ctx, doer, res, opts(o))
	if err != nil {
		return iacGitDrift{State: "unreadable"}
	}
	plan := iac.PlanFor(st, res, o)
	d := iacGitDrift{State: "same", Summary: &plan.Summary}
	if plan.Pending() {
		d.State = "differs"
		d.Changes = driftChanges(plan)
	}
	return d
}

func driftChanges(p iac.Plan) []iac.Change {
	out := make([]iac.Change, 0, len(p.Changes))
	for _, c := range p.Changes {
		if c.Action != iac.ActionNoop {
			out = append(out, c)
		}
	}
	return out
}

func iacExportPRBody(app string, r iacGitExportResponse) string {
	var b strings.Builder
	b.WriteString("Exported " + app + " to " + r.Path + " from live state. Env values are placeholders and secrets are references, never values.\n\n")
	b.WriteString("Compared with the previous file: " + r.Drift.State + ".\n")
	for _, w := range r.Warnings {
		b.WriteString("\nNote: " + w)
	}
	return b.String()
}
