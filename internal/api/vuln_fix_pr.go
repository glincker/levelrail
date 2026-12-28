package api

import (
	"errors"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/repofix"
)

type vulnFixesResource struct {
	DeploymentID string            `json:"deployment_id,omitempty"`
	Repo         string            `json:"repo,omitempty"`
	Base         string            `json:"base,omitempty"`
	Fixes        []repofix.DepBump `json:"fixes"`
	// Reason says why the list is empty.
	Reason string `json:"reason,omitempty"`
}

type vulnFixRequest struct {
	DeploymentID string `json:"deployment_id"`
	Package      string `json:"package"`
	Digest       string `json:"digest"`
}

type vulnFixPRResource struct {
	PullRequest *gitwriteback.PullRequest `json:"pull_request,omitempty"`
	Branch      string                    `json:"branch"`
	Note        string                    `json:"note"`
}

// vulnFixPlan computes the manifest changes for one scanned deployment, by
// default the last good one. On an error it has already written the response.
func (rt *Router) vulnFixPlan(w http.ResponseWriter, r *http.Request, deployID string, write bool) (vulnFixesResource, repoFixPlan, bool) {
	// ref: 549020f0968d
	ctx := r.Context()
	out := vulnFixesResource{Fixes: []repofix.DepBump{}}
	if !rt.supplyChainReady(w, r) {
		return out, repoFixPlan{}, false
	}
	app := r.PathValue("name")
	if deployID == "" {
		last, ok := rt.lastSucceededAttempt(ctx, app)
		if !ok {
			out.Reason = "no successful deploy to check yet"
			return out, repoFixPlan{}, true
		}
		deployID = last.ID
	}
	out.DeploymentID = deployID
	rec, err := rt.supplyChain.Get(ctx, app, deployID)
	if err != nil {
		rt.writeSupplyChainError(w, err, "api: vuln fixes: load scan failed", app, slog.String("deployment_id", deployID))
		return out, repoFixPlan{}, false
	}
	if rec.Scan == nil {
		out.Reason = "this deploy has no vulnerability scan"
		return out, repoFixPlan{}, true
	}
	gs, target, reason, err := rt.repoFixTarget(r, app, write)
	if errors.Is(err, errRepoFixSharedWrite) {
		writeError(w, http.StatusForbidden, repoFixSharedWriteMessage)
		return out, target, false
	}
	if err != nil {
		rt.writebackError(w, "api: vuln fixes: find repository failed", err)
		return out, target, false
	}
	if reason != "" {
		out.Reason = reason
		return out, target, true
	}
	out.Repo, out.Base = target.Repo, target.Base
	dir := strings.Trim(path.Clean("/"+gs.BaseDirectory), "/")
	read := repoFixReader(ctx, target)
	files := map[string]string{}
	for _, name := range []string{repofix.ManifestNPM, repofix.ManifestPip, repofix.ManifestGo} {
		text, found, err := read(path.Join(dir, name))
		if err != nil {
			rt.writebackError(w, "api: vuln fixes: read repository failed", err)
			return out, target, false
		}
		if found {
			files[name] = text
		}
	}
	findings := make([]repofix.DepFinding, 0, len(rec.Scan.Top))
	for _, v := range rec.Scan.Top {
		findings = append(findings, repofix.DepFinding{ID: v.ID, Package: v.Package, Version: v.Version, Fixed: v.FixedVersion, Severity: v.Severity})
	}
	out.Fixes = repofix.PlanDepBumps(repofix.Source{Instance: target.instance, Repo: target.Repo, Base: target.Base}, dir, files, findings)
	if len(out.Fixes) == 0 {
		out.Reason = "none of the listed findings is a direct dependency with a newer fixed version"
	}
	return out, target, true
}

// handleGetVulnFixes handles GET /api/v1/apps/{name}/vuln-fixes.
func (rt *Router) handleGetVulnFixes(w http.ResponseWriter, r *http.Request) {
	out, _, ok := rt.vulnFixPlan(w, r, r.URL.Query().Get("deployment_id"), false)
	if ok {
		writeJSON(w, http.StatusOK, out)
	}
}

// handleVulnFixPR opens a pull request that upgrades vulnerable dependencies.
// handleVulnFixPR handles POST /api/v1/apps/{name}/vuln-fixes/pull-request.
func (rt *Router) handleVulnFixPR(w http.ResponseWriter, r *http.Request) {
	var req vulnFixRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.DeploymentID == "" || req.Package == "" || req.Digest == "" {
		writeError(w, http.StatusBadRequest, "deployment_id, package and digest are required, as returned by the preview")
		return
	}
	plan, target, ok := rt.vulnFixPlan(w, r, req.DeploymentID, true)
	if !ok {
		return
	}
	i := slices.IndexFunc(plan.Fixes, func(f repofix.DepBump) bool { return f.Package == req.Package })
	if i < 0 || plan.Fixes[i].Digest != req.Digest {
		writeError(w, http.StatusConflict, "the change is different from the one you reviewed, look at the preview again")
		return
	}
	fix := plan.Fixes[i]
	_, lim := rt.writebackSettings(r.Context(), target.repo)
	branch := lim.BranchPrefix + "deps-" + fix.Digest[:10]
	head, err := repoFixHead(r.Context(), target, branch)
	if err != nil {
		rt.writebackError(w, "api: vuln fix: look up branch failed", err)
		return
	}
	if head != "" {
		writeError(w, http.StatusConflict, "the branch "+branch+" already has this change: open or merge its pull request on the git host")
		return
	}
	title := "Update " + fix.Package + " from " + fix.From + " to " + fix.To
	// Advisory ids are left out: a pull request may be public.
	body := "This raises one direct dependency to a release with published fixes."
	if fix.Note != "" {
		body += "\n\n" + fix.Note
	}
	if fix.Major {
		body += "\n\nThis is a major version change and can break behaviour."
	}
	resp, ok := rt.writeAndOpenPR(w, r, target.repo, gitCommitBody{
		Base: target.Base, Branch: branch, Message: "fix: " + strings.ToLower(title[:1]) + title[1:],
		Changes: []gitwriteback.Change{{Path: fix.Path, Content: fix.After}},
		OpenPR:  true, PRTitle: title, PRBody: body, baseSHA: target.baseSHA,
	}, target.cred)
	if !ok {
		return
	}
	writeJSON(w, http.StatusCreated, vulnFixPRResource{PullRequest: resp.PullRequest, Branch: branch,
		Note: "With pull request previews on, a preview builds this change. Check it before you merge."})
}
