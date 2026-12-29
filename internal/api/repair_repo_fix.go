package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/deploy/secretscan"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/repofix"
	"github.com/glincker/levelrail/internal/store"
)

// Reasons a failed deploy has no repository fix. They are stable for clients.
const (
	repoFixNotFailed    = "not_failed"
	repoFixNoCause      = "no_known_cause"
	repoFixNoSource     = "no_git_source"
	repoFixUnsupported  = "unsupported_host"
	repoFixNoCredential = "no_connection"
	repoFixNoChange     = "no_change_needed"
	repoFixHasSecret    = "file_has_secret"
)

// errRepoFixSharedWrite refuses a write with a credential that is not the app's own.
var errRepoFixSharedWrite = errors.New("api: repo fix: shared git connection needs " + AbilityWriteSensitive)

const defaultGitHubInstance = "https://github.com"

type repoFixResource struct {
	DeployID string `json:"deploy_id"`
	Repo     string `json:"repo,omitempty"`
	// Provider is the git host: github, gitlab, gitea, forgejo, bitbucket or azure_devops.
	Provider string `json:"provider,omitempty"`
	// Base is the branch the pull request goes into.
	Base   string        `json:"base,omitempty"`
	Fixes  []repofix.Fix `json:"fixes"`
	Reason string        `json:"reason,omitempty"`
}

type repoFixOpenRequest struct {
	DeployID string `json:"deploy_id"`
	Code     string `json:"code"`
	// Digest echoes the change the caller reviewed.
	Digest string `json:"digest"`
}

type repoFixOpenResource struct {
	PullRequest     gitwriteback.PullRequest `json:"pull_request"`
	Provider        string                   `json:"provider"`
	CommitSHA       string                   `json:"commit_sha"`
	SwitchBuildType string                   `json:"switch_build_type,omitempty"`
}

// repoFixPlan is one computed answer plus what a write needs.
type repoFixPlan struct {
	repoFixResource
	repo gitwriteback.Repo
	cred gitWriteCredential
	// baseSHA is the one commit every read and the write use.
	baseSHA  string
	instance string
}

const repoFixSharedWriteMessage = "opening a pull request with a shared git connection needs " + AbilityWriteSensitive + " on the account, not only on this app"

// repoFixTarget finds an app's repository, its own credential and the pinned
// head of the built branch. A non-empty reason means there is nothing to work on.
func (rt *Router) repoFixTarget(r *http.Request, app string, write bool) (store.GitSource, repoFixPlan, string, error) {
	ctx := r.Context()
	var t repoFixPlan
	if rt.gitSources == nil {
		return store.GitSource{}, t, repoFixNoSource, nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, app)
	if errors.Is(err, store.ErrGitSourceNotFound) || (err == nil && gs == nil) {
		return store.GitSource{}, t, repoFixNoSource, nil
	}
	if err != nil {
		return store.GitSource{}, t, "", fmt.Errorf("load git source: %w", err)
	}
	target, ok, err := rt.repoFixTargetOf(ctx, *gs)
	if err != nil {
		return *gs, t, "", fmt.Errorf("find git host: %w", err)
	}
	if !ok {
		return *gs, t, repoFixUnsupported, nil
	}
	cred, ok, err := rt.repoFixCredential(r, *gs, target, write)
	if err != nil {
		return *gs, t, "", err
	}
	if !ok {
		return *gs, t, repoFixNoCredential, nil
	}
	t.repo, t.cred, t.instance, t.Repo, t.Base = target.repo, cred, target.instance, target.repo.Owner+"/"+target.repo.Name, gs.Branch
	t.Provider = cred.forge.providerName()
	t.baseSHA, err = repoFixHead(ctx, t, t.Base)
	// A clone only token is a connection to fix, not a failure of this page.
	if !write && target.provider != "" && errors.Is(err, gitwriteback.ErrNeedsWriteApp) {
		return *gs, t, repoFixNoCredential, nil
	}
	if err != nil {
		return *gs, t, "", fmt.Errorf("look up base branch: %w", err)
	}
	if t.baseSHA == "" {
		return *gs, t, repoFixNoChange, nil
	}
	return *gs, t, "", nil
}

// handleRepoFixPreview shows the exact file change that would fix a failed build, without writing anything.
func (rt *Router) handleRepoFixPreview(w http.ResponseWriter, r *http.Request) {
	plan, ok := rt.repoFixPlan(w, r, r.URL.Query().Get("deploy_id"), false)
	if ok {
		writeJSON(w, http.StatusOK, plan.repoFixResource)
	}
}

// handleRepoFixOpenPR opens a pull request with one reviewed file change, using only the app's own git connection.
func (rt *Router) handleRepoFixOpenPR(w http.ResponseWriter, r *http.Request) {
	var req repoFixOpenRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.DeployID == "" || req.Code == "" || req.Digest == "" {
		writeError(w, http.StatusBadRequest, "deploy_id, code and digest are required, as returned by the preview")
		return
	}
	plan, ok := rt.repoFixPlan(w, r, req.DeployID, true)
	if !ok {
		return
	}
	i := slices.IndexFunc(plan.Fixes, func(f repofix.Fix) bool { return f.Code == req.Code })
	if i < 0 || plan.Fixes[i].Digest != req.Digest {
		writeError(w, http.StatusConflict, "the change is different from the one you reviewed, look at the preview again")
		return
	}
	fix := plan.Fixes[i]
	_, lim := rt.writebackSettings(r.Context(), plan.repo)
	branch := lim.BranchPrefix + "fix-" + strings.ReplaceAll(fix.Code, "_", "-") + "-" + fix.Digest[:10]
	head, err := repoFixHead(r.Context(), plan, branch)
	if err != nil {
		rt.writebackError(w, "api: repo fix: look up branch failed", err)
		return
	}
	if head != "" {
		writeError(w, http.StatusConflict, "the branch "+branch+" already has this change: open or merge its pull request on the git host, or delete the branch and try again")
		return
	}
	resp, ok := rt.writeAndOpenPR(w, r, plan.repo, gitCommitBody{
		Base: plan.Base, Branch: branch, Message: "fix: " + strings.ToLower(fix.Title[:1]) + fix.Title[1:],
		Changes: []gitwriteback.Change{{Path: fix.Path, Content: fix.After}},
		OpenPR:  true, PRTitle: fix.Title, PRBody: repoFixPRBody(plan.DeployID, plan.Provider, fix),
		baseSHA: plan.baseSHA,
	}, plan.cred)
	if !ok {
		return
	}
	out := repoFixOpenResource{Provider: plan.Provider, CommitSHA: resp.CommitSHA, SwitchBuildType: fix.SwitchBuildType}
	if resp.PullRequest != nil {
		out.PullRequest = *resp.PullRequest
	}
	writeJSON(w, http.StatusCreated, out)
}

// repoFixPRBody holds fixed text only: a build log can be written by anyone who
// can push a dependency, and a pull request may be public.
func repoFixPRBody(deployID, provider string, f repofix.Fix) string {
	kind := "pull request"
	if provider == gitProviderGitLab {
		kind = "merge request"
	}
	what := "failed to build"
	if f.Code == repofix.CodeAllowedHosts {
		what = "refused requests for its domain"
	}
	b := "Deploy `" + deployID + "` " + what + ". This changes `" + strings.ReplaceAll(f.Path, "`", "") + "` to address the cause.\n\n" +
		"The change comes from a fixed rule and was reviewed before this " + kind + " was opened. Check it before you merge."
	if f.SwitchBuildType != "" {
		b += "\n\nAfter merging, set the app's build method to `" + f.SwitchBuildType + "`."
	}
	return b
}

// repoFixHead returns a branch's head commit, or "" for a missing branch. GitHub answers 422 for an unknown ref.
func repoFixHead(ctx context.Context, p repoFixPlan, branch string) (string, error) {
	sha, err := p.cred.prov.HeadCommit(ctx, p.cred.tok, p.repo, branch)
	var apiErr *gitprovider.APIError
	switch {
	case err == nil:
		return sha, nil
	case errors.Is(err, gitwriteback.ErrNotFound):
		return "", nil
	case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnprocessableEntity:
		return "", nil
	}
	return "", err
}

// repoFixPlan computes the fixes for one failed deploy. On an error it has already written the response.
func (rt *Router) repoFixPlan(w http.ResponseWriter, r *http.Request, deployID string, write bool) (repoFixPlan, bool) {
	ctx := r.Context()
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return repoFixPlan{}, false
	}
	fail := func(what string, err error) (repoFixPlan, bool) {
		rt.internalError(w, "api: repo fix: "+what+" failed", err, slog.String("name", svc.Name))
		return repoFixPlan{}, false
	}
	attempt, err := rt.resolveDiagnosisAttempt(ctx, svc.Name, deployID)
	if errors.Is(err, store.ErrDeployAttemptNotFound) || (err == nil && attempt == nil) {
		writeError(w, http.StatusNotFound, "deploy attempt not found")
		return repoFixPlan{}, false
	}
	if err != nil {
		return fail("load deploy", err)
	}
	plan := repoFixPlan{repoFixResource: repoFixResource{DeployID: attempt.ID, Fixes: []repofix.Fix{}}}
	none := func(reason string) (repoFixPlan, bool) {
		plan.Reason = reason
		return plan, true
	}
	in, _, err := rt.diagnosisInput(ctx, svc, attempt)
	if err != nil {
		return fail("diagnose", err)
	}
	ev := repoFixEvidence(in, core.Diagnose(ctx, in).Causes, rt.appOwnHosts(ctx, svc))
	// A refused host shows only once the app runs, so it needs no failed build.
	if ev.RejectedHost == "" && !attemptFailedDuringBuild(attempt) {
		return none(repoFixNotFailed)
	}
	if !ev.Any() {
		return none(repoFixNoCause)
	}
	gs, t, reason, err := rt.repoFixTarget(r, svc.Name, write)
	if errors.Is(err, errRepoFixSharedWrite) {
		writeError(w, http.StatusForbidden, repoFixSharedWriteMessage)
		return repoFixPlan{}, false
	}
	if err != nil {
		rt.writebackError(w, "api: repo fix: open repository failed", err)
		return repoFixPlan{}, false
	}
	// Repository and branch are named even when the branch is missing.
	plan.repo, plan.cred, plan.Repo, plan.Base, plan.baseSHA, plan.Provider = t.repo, t.cred, t.Repo, t.Base, t.baseSHA, t.Provider
	if reason != "" {
		return none(reason)
	}
	src := repofix.Source{
		BuildType: gs.BuildType, BuildPath: gs.BuildPath, BaseDir: gs.BaseDirectory,
		Instance: t.instance, Repo: plan.Repo, Base: plan.Base,
	}
	fixes, err := repofix.Plan(src, ev, repoFixReader(ctx, plan))
	if err != nil {
		rt.writebackError(w, "api: repo fix: read repository failed", err)
		return repoFixPlan{}, false
	}
	hidden := false
	for _, f := range fixes {
		// A file that holds a credential is neither shown nor copied to a new branch.
		if len(gitwriteback.ScanChanges([]gitwriteback.Change{{Path: f.Path, Content: f.Before}, {Path: f.Path, Content: f.After}}, secretscan.DefaultLimits())) > 0 {
			hidden = true
			continue
		}
		if f.ChangedSinceDeploy, err = repoFixChanged(ctx, plan, attempt.CommitSHA, f); err != nil {
			rt.writebackError(w, "api: repo fix: read failed commit failed", err)
			return repoFixPlan{}, false
		}
		plan.Fixes = append(plan.Fixes, f)
	}
	switch {
	case len(plan.Fixes) > 0:
	case hidden:
		plan.Reason = repoFixHasSecret
	default:
		plan.Reason = repoFixNoChange
	}
	return plan, true
}

// repoFixRepo reads owner and name from an https GitHub URL, on github.com or the connected instance.
func (rt *Router) repoFixRepo(ctx context.Context, repoURL string) (instance string, repo gitwriteback.Repo, ok bool) {
	instances := []string{defaultGitHubInstance}
	if rt.githubApp != nil {
		if conn, err := rt.githubApp.GetGitHubAppConnection(ctx); err == nil && conn.InstanceURL != "" {
			instances = append(instances, conn.InstanceURL)
		}
	}
	for _, inst := range instances {
		if owner, name, ok := githubOwnerRepoFromURL(repoURL, inst); ok {
			return inst, gitwriteback.Repo{Owner: owner, Name: name}, true
		}
	}
	return "", gitwriteback.Repo{}, false
}

// repoFixCredential picks the credential this app's own source clones with, and
// never one stored for another app. The GitHub App counts only when an instance
// level writer connected the source and the caller may use it. Writing with a
// shared credential also needs the ability the plain commit endpoint needs.
func (rt *Router) repoFixCredential(r *http.Request, gs store.GitSource, target repoFixTarget, write bool) (gitWriteCredential, bool, error) {
	ctx, repo := r.Context(), target.repo
	// The account must belong to an instance level source and serve this very instance:
	// two Azure DevOps organizations share one host.
	mayConnect := connectionForgeAllowed(ctx, &gs) && (target.provider == "" || target.connection == gs.ConnectionID)
	mayShare := !write || rt.callerHasAbility(r, AbilityWriteSensitive)
	cred := gitWriteCredential{forge: writebackForge{provider: target.provider}}
	if target.provider == "" {
		client := rt.githubClientForWriteback()
		cred.prov = &gitwriteback.GitHub{HTTP: client.HTTP, API: client.APIBaseURL(target.instance)}
	} else {
		cred.prov = rt.forgeProvider(target.provider, target.instance)
	}
	if cred.tok = rt.storedGitSourceToken(ctx, gs.ServiceName, gs.RepoURL); cred.tok != "" {
		cred.via = "app_token"
	} else if mayConnect {
		cred.tok = rt.connectionCloneToken(ctx, gs.ServiceName, gs.RepoURL)
	}
	switch {
	case cred.via != "":
	case cred.tok != "":
		if !mayShare {
			return gitWriteCredential{}, false, errRepoFixSharedWrite
		}
		cred.via, cred.forge.connection = "git_connection", gs.ConnectionID
	default:
		if target.provider != "" || gs.ConnectionID != "" || !gs.AppAuth || !gitHubAppTokenAllowed(ctx) || rt.githubAppSecrets == nil {
			return gitWriteCredential{}, false, nil
		}
		if !mayShare {
			return gitWriteCredential{}, false, errRepoFixSharedWrite
		}
		perms := cloneTokenPermissions
		if write {
			perms = gitWriteTokenPermissions
		}
		tok, err := rt.mintGitHubAppRepoToken(ctx, repo.Owner, repo.Name, perms)
		if appUnavailable(err) {
			return gitWriteCredential{}, false, nil
		}
		if err != nil {
			return gitWriteCredential{}, false, err
		}
		cred.tok, cred.via = tok, "github_app"
	}
	if target.provider == "" && rt.gitWriteback != nil {
		prov, _, err := rt.gitWriteback.connect(ctx, repo.Owner, repo.Name, write)
		if err != nil {
			return gitWriteCredential{}, false, err
		}
		cred.prov = prov
	}
	return cred, true, nil
}

// repoFixReader reads the pinned base commit, listing each directory once so probing
// for files that are not there costs no request.
func repoFixReader(ctx context.Context, p repoFixPlan) repofix.Reader {
	dirs := map[string]map[string]string{}
	list := func(dir string) (map[string]string, error) {
		if got, ok := dirs[dir]; ok {
			return got, nil
		}
		entries, err := p.cred.prov.ListDir(ctx, p.cred.tok, p.repo, p.baseSHA, dir)
		if err != nil && !errors.Is(err, gitwriteback.ErrNotFound) {
			return nil, fmt.Errorf("list repository directory: %w", err)
		}
		got := map[string]string{}
		for _, e := range entries {
			got[e.Path] = e.Type
		}
		dirs[dir] = got
		return got, nil
	}
	return func(name string) (string, bool, error) {
		segs := strings.Split(path.Clean(name), "/")
		for i := range segs {
			dir := strings.Join(segs[:i], "/")
			entries, err := list(dir)
			if err != nil {
				return "", false, err
			}
			want := "dir"
			if i == len(segs)-1 {
				want = "file"
			}
			if entries[path.Join(dir, segs[i])] != want {
				return "", false, nil
			}
		}
		f, err := p.cred.prov.GetFile(ctx, p.cred.tok, p.repo, p.baseSHA, path.Clean(name))
		if errors.Is(err, gitwriteback.ErrNotFound) {
			return "", false, nil
		}
		return f.Content, err == nil, err
	}
}

// repoFixChanged reports whether the file differs from the one the failed deploy built.
func repoFixChanged(ctx context.Context, p repoFixPlan, commit string, f repofix.Fix) (bool, error) {
	if commit == "" {
		return false, nil
	}
	old, err := p.cred.prov.GetFile(ctx, p.cred.tok, p.repo, commit, f.Path)
	if errors.Is(err, gitwriteback.ErrNotFound) {
		return !f.NewFile, nil
	}
	return err == nil && (f.NewFile || old.Content != f.Before), err
}

var noBuildPlanRe = lazyre.New(`(?i)could(?:n't| not) determine how to build|failed to generate build plan|no provider (?:found|matched|detected)`)

// repoFixEvidence reads the failure signals and the causes found in them; own are the names the app is served on.
func repoFixEvidence(in diagnose.Input, causes []diagnose.Cause, own []string) repofix.Evidence {
	var ev repofix.Evidence
	for _, c := range causes {
		switch c.Code {
		case diagnose.CauseMissingStartCommand:
			ev.MissingStart = true
		case diagnose.CauseNodeVersion:
			ev.NodeMajor, _ = diagnose.NodeMajorRequired(in)
		case diagnose.CauseHostRejected:
			if len(c.Evidence) > 0 {
				ev.Framework, ev.RejectedHost, _ = diagnose.RejectedHost(c.Evidence[0].Excerpt, own)
			}
		}
	}
	if in.Attempt != nil && noBuildPlanRe.MatchString(in.Attempt.Error) {
		ev.NoBuildPlan = true
	}
	ev.NoBuildPlan = ev.NoBuildPlan || slices.ContainsFunc(in.RecentLogLines, noBuildPlanRe.MatchString)
	return ev
}
