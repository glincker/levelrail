package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

// protectedEnvironmentOf returns the protected environment a service lives in.
// found is false for an unprotected or untagged service.
func (rt *Router) protectedEnvironmentOf(ctx context.Context, name string) (env store.Environment, found bool, err error) {
	if rt.apps == nil || rt.environments == nil {
		return store.Environment{}, false, nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return rt.composeProtectedEnvironment(ctx, name)
	}
	if err != nil {
		return store.Environment{}, false, fmt.Errorf("load service: %w", err)
	}
	if svc == nil || svc.EnvironmentID == "" {
		return store.Environment{}, false, nil
	}
	e, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return store.Environment{}, false, nil
	}
	if err != nil {
		return store.Environment{}, false, err
	}
	return e, e.Protected, nil
}

// refuseIfProtectedEnvironment stops a direct write to what runs in a protected
// environment, so the change goes through the approval flow instead. hint says
// which path does take approval. true means a response was written.
func (rt *Router) refuseIfProtectedEnvironment(w http.ResponseWriter, r *http.Request, name, hint string) bool {
	_, protected, err := rt.protectedEnvironmentOf(r.Context(), name)
	if err != nil {
		rt.logger.Error("api: check protected environment failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusServiceUnavailable, "could not check whether this app needs deploy approval, retry later")
		return true
	}
	if protected {
		writeError(w, http.StatusConflict, "this app is in a protected environment: "+hint)
		return true
	}
	return false
}

// directDeployGate is the environment and freeze gate for deploy-capable routes
// that bypass applyDeploy. A freeze has no override here; use /deploys for that.
func (rt *Router) directDeployGate(w http.ResponseWriter, r *http.Request, name string) bool {
	return rt.deployGateWithHint(w, r, name, hintDeployThroughApproval)
}

// deployGateWithHint is directDeployGate with route-specific refusal text.
func (rt *Router) deployGateWithHint(w http.ResponseWriter, r *http.Request, name, hint string) bool {
	if rt.refuseIfProtectedEnvironment(w, r, name, hint) {
		return false
	}
	_, ok := rt.freezeGate(w, r, name, freezeOverride{})
	return ok
}

// Each hint names a path that does take approval for that kind of change.
const (
	hintDeployThroughApproval    = "deploy it with POST /api/v1/apps/{name}/deploys so it goes through approval"
	hintComposeThroughApproval   = "send the compose file to POST /api/v1/apps/{name}/compose, which is held for approval"
	hintComposeRedeployProtected = "a redeploy is not held for approval; send the compose file to POST /api/v1/apps/{name}/compose, which is"
	hintTemplateUpgradeProtected = "a template upgrade is not held for approval; send the upgraded compose file to POST /api/v1/apps/{name}/compose, which is"
	hintBuildProtected           = "push to the app's git source so the build is held for approval, or deploy a built image with POST /api/v1/apps/{name}/deploys"
	hintRuntimeChangeProtected   = "promote the change from an unprotected environment, or have an admin lift the protection first"
	hintBundleReplaceProtected   = "import under another name, or send the compose file to POST /api/v1/apps/{name}/compose, which is held for approval"
	hintDeleteProtected          = "deleting it needs approval, so lift the protection or move it to an unprotected environment first"
	hintVolumeDataProtected      = "changing its volume data needs approval, so make the change through the approval flow"
	hintTrafficShiftProtected    = "roll the new image out with POST /api/v1/apps/{name}/deploys, which goes through approval"
)

// composeProtectedGate holds a compose deploy into a protected environment as
// an approval request. Options a replay cannot carry safely are refused instead.
func (rt *Router) composeProtectedGate(w http.ResponseWriter, r *http.Request, name string, body []byte, opts composeDeployOpts, bindMounts bool) bool {
	// noCaller is the git path, held upstream by holdIfProtected before it gets here.
	if opts.approved || opts.noCaller {
		return true
	}
	_, protected, err := rt.protectedEnvironmentOf(r.Context(), name)
	if err != nil {
		rt.logger.Error("api: check protected environment failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusServiceUnavailable, "could not check whether this app needs deploy approval, retry later")
		return false
	}
	if !protected {
		return true
	}
	actorType, actorID, actorName, ok := rt.currentActor(r)
	if !ok || len(opts.interpEnv) > 0 || len(opts.promptedArgs) > 0 || opts.suspended || opts.capGate != nil || opts.node != nil || opts.isTrial || opts.databaseLinks != nil {
		writeError(w, http.StatusConflict, "this app is in a protected environment: "+hintComposeThroughApproval)
		return false
	}
	hr := deploy.HeldRequest{
		Kind: deploy.HeldKindCompose, Compose: string(body), ComposeSource: opts.source, TemplateID: opts.templateID,
		Profiles: opts.profiles, CapGrants: opts.capGrants, DropUngrantedCaps: opts.dropUngrantedCaps, AllowBindMounts: bindMounts,
	}
	actor := ApprovalActor{Type: actorType, ID: actorID, Name: actorName}
	_, status, msg := rt.holdIfProtected(r.Context(), name, hr, name+":compose", store.DeployAttemptSourceCompose, actor)
	msg = strings.TrimSpace(msg)
	if status != http.StatusAccepted {
		writeError(w, status, msg)
		return false
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "held", "message": msg})
	return false
}

// replayHeldCompose deploys an approved compose hold exactly as it was held.
func (rt *Router) replayHeldCompose(ctx context.Context, name, attemptID string, req deploy.HeldRequest) error {
	hreq := httptest.NewRequestWithContext(withSystemDeploy(ctx), http.MethodPost, "/api/v1/apps/"+url.PathEscape(name)+"/compose", nil)
	rec := httptest.NewRecorder()
	_, ok := rt.lockedComposeDeploy(rec, hreq, name, []byte(req.Compose), composeDeployOpts{
		profiles: req.Profiles, source: req.ComposeSource, templateID: req.TemplateID, capGrants: req.CapGrants,
		dropUngrantedCaps: req.DropUngrantedCaps, actor: "approval:" + attemptID, approved: true, allowBindMounts: req.AllowBindMounts,
	})
	if !ok {
		return errors.New("compose deploy refused: " + importErrorText(rec.Body.Bytes()))
	}
	rt.changes.Publish(changeCompose, name)
	return nil
}

// holdIfProtected parks an automatic deploy for approval before any build
// starts. handled is false when the environment is not protected, so callers
// proceed exactly as before.
func (rt *Router) holdIfProtected(ctx context.Context, name string, hr deploy.HeldRequest, image, source string, actor ApprovalActor) (handled bool, status int, msg string) {
	env, protected, err := rt.protectedEnvironmentOf(ctx, name)
	if err != nil {
		rt.logger.Error("api: check environment protection failed", slog.String("name", name), slog.String("error", err.Error()))
		return true, http.StatusServiceUnavailable, "deferred: environment protection could not be checked, retry later\n"
	}
	if !protected {
		return false, 0, ""
	}
	rt.supersedeHeldDeploys(ctx, name)
	hr.BuildSettings = rt.snapshotBuildSettings(ctx, name)
	id, err := rt.HoldForApproval(ctx, env, name, image, source, hr, actor)
	if err != nil {
		rt.logger.Error("api: hold protected deploy failed", slog.String("name", name), slog.String("error", err.Error()))
		return true, http.StatusServiceUnavailable, "deferred: the deploy could not be parked for approval, retry later\n"
	}
	return true, http.StatusAccepted, fmt.Sprintf("held: environment %q is protected, the deploy awaits approval %s\n", env.Name, id)
}

// holdIfSiblingGated parks a services fan-out push when any other service of the
// app sits in a frozen or protected environment, since only the owner row was gated.
// The hold is recorded under name so the approved replay fans out again.
func (rt *Router) holdIfSiblingGated(ctx context.Context, name string, hr deploy.HeldRequest, image, source string, actor ApprovalActor) (handled bool, status int, msg string) {
	if rt.gitSources == nil || rt.apps == nil {
		return false, 0, ""
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil || len(gs.Services) == 0 {
		return false, 0, ""
	}
	appName := name
	if owner, err := rt.apps.GetDesiredService(ctx, name); err == nil && owner.AppID != "" {
		appName = owner.AppID
	}
	for _, sib := range specServiceNames(appName, "", gs.Services) {
		if sib == name {
			continue
		}
		if _, err := rt.apps.GetDesiredService(ctx, sib); err != nil {
			continue
		}
		if rt.deploySafety != nil && freezeOverrideNoteFrom(ctx) == "" {
			fs, err := deploy.CheckFreeze(ctx, rt.deploySafety, sib, time.Now())
			if err == nil && fs.Frozen {
				id, herr := deploy.HoldDeploy(ctx, rt.deploySafety, name, image, source, hr, fs)
				if herr != nil {
					rt.logger.Error("api: hold frozen sibling deploy failed", slog.String("name", name), slog.String("error", herr.Error()))
					return true, http.StatusServiceUnavailable, "deferred: the deploy could not be held for a frozen service, retry later\n"
				}
				return true, http.StatusAccepted, fmt.Sprintf("held: service %q is frozen, deploy %s will run when the window ends\n", sib, id)
			}
		}
		env, protected, err := rt.protectedEnvironmentOf(ctx, sib)
		if err != nil {
			rt.logger.Error("api: check sibling environment protection failed", slog.String("name", sib), slog.String("error", err.Error()))
			return true, http.StatusServiceUnavailable, "deferred: environment protection could not be checked, retry later\n"
		}
		if !protected {
			continue
		}
		rt.supersedeHeldDeploys(ctx, name)
		hr.BuildSettings = rt.snapshotBuildSettings(ctx, name)
		id, err := rt.HoldForApproval(ctx, env, name, image, source, hr, actor)
		if err != nil {
			rt.logger.Error("api: hold protected sibling deploy failed", slog.String("name", name), slog.String("error", err.Error()))
			return true, http.StatusServiceUnavailable, "deferred: the deploy could not be parked for approval, retry later\n"
		}
		return true, http.StatusAccepted, fmt.Sprintf("held: environment %q is protected, the deploy awaits approval %s\n", env.Name, id)
	}
	return false, 0, ""
}

// supersedeHeldDeploys expires pending replay approvals for name so only the
// newest hold stays decidable.
func (rt *Router) supersedeHeldDeploys(ctx context.Context, name string) {
	if rt.deployApprovals == nil {
		return
	}
	pending, err := rt.deployApprovals.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, name)
	if err != nil {
		rt.logger.Warn("api: list pending approvals failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	now := store.FormatAuditTime(time.Now())
	for _, a := range pending {
		if a.Action != store.DeployApprovalActionReplay || a.HeldAttemptID == "" {
			continue
		}
		ok, err := rt.deployApprovals.DecideDeployApproval(ctx, a.ID, store.DeployApprovalStatusExpired, "", "", "", "Superseded", now)
		if err != nil || !ok {
			continue
		}
		rt.failAwaitingAttempt(ctx, a, "Superseded")
	}
}

// heldRefPrefix namespaces the mirror refs that keep held pushes alive.
const heldRefPrefix = "refs/held/"

// pinBranchSHA resolves the commit a branch points at now, so a hold replays
// that commit even if the branch moves before approval.
func (rt *Router) pinBranchSHA(ctx context.Context, name, branch string) (string, error) {
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil {
		return "", errors.New("no git source connected")
	}
	token, err := rt.resolveGitSourceDeployToken(ctx, name)
	if err != nil {
		return "", fmt.Errorf("resolve deploy token: %w", err)
	}
	sha, err := rt.resolveBranchSHA(rt.gitAuthCtx(ctx, name, gs.RepoURL), gs.RepoURL, branch, token)
	if err != nil {
		return "", fmt.Errorf("resolve latest commit: %w", err)
	}
	return sha, nil
}

// resolveTagSHAFunc is a seam so tests need no network.
type resolveTagSHAFunc func(ctx context.Context, repoURL, tag, token string) (string, error)

var resolveTagSHA resolveTagSHAFunc = resolveRemoteTagSHA

// resolveRemoteTagSHA returns the commit a tag points at, peeling annotated tags.
func resolveRemoteTagSHA(ctx context.Context, repoURL, tag, token string) (string, error) {
	remote := git.NewRemote(memory.NewStorage(), &config.RemoteConfig{Name: "origin", URLs: []string{repoURL}})
	auth, err := sourcecache.RemoteAuth(ctx, repoURL, token)
	if err != nil {
		return "", fmt.Errorf("list refs: %w", err)
	}
	refs, err := remote.ListContext(ctx, &git.ListOptions{PeelingOption: git.AppendPeeled, Auth: auth})
	if err != nil {
		return "", fmt.Errorf("list refs: %w", err)
	}
	want := "refs/tags/" + tag
	var plain string
	for _, ref := range refs {
		switch ref.Name().String() {
		case want + "^{}":
			return ref.Hash().String(), nil
		case want:
			plain = ref.Hash().String()
		}
	}
	if plain == "" {
		return "", fmt.Errorf("tag %q not found", tag)
	}
	return plain, nil
}

func (rt *Router) pinTagSHA(ctx context.Context, name, repoURL, tag string) (string, error) {
	token, err := rt.resolveGitSourceDeployToken(ctx, name)
	if err != nil {
		return "", fmt.Errorf("resolve deploy token: %w", err)
	}
	return resolveTagSHA(rt.gitAuthCtx(ctx, name, repoURL), repoURL, tag, token)
}

// holdGitPush parks a validated push on a protected app. The pushed commit is
// kept under a held ref, so a later push or the quota reset cannot drop it
// before the hold is decided. handled is false for an unprotected app.
func (rt *Router) holdGitPush(ctx context.Context, name string, plan *gitPushPlan) (handled bool, msg string, parked bool) {
	_, protected, err := rt.protectedEnvironmentOf(ctx, name)
	if err != nil {
		rt.logger.Error("api: git push: check environment protection failed", slog.String("name", name), slog.String("error", err.Error()))
		return true, "Environment protection could not be checked. Push again later.", false
	}
	if !protected {
		return false, "", false
	}
	refID, err := store.NewDeployAttemptID()
	if err != nil {
		return true, "The push could not be parked for approval. Push again later.", false
	}
	hash := plan.cmd.New.String()
	heldRef := heldRefPrefix + refID
	if err := plan.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.ReferenceName(heldRef), plan.cmd.New)); err != nil {
		rt.logger.Error("api: git push: keep held commit failed", slog.String("name", name), slog.String("error", err.Error()))
		return true, "The push could not be parked for approval. Push again later.", false
	}
	hr := deploy.HeldRequest{
		Kind: deploy.HeldKindPush, CheckoutRef: hash, CommitLabel: hash, CommitSHA: hash,
		Branch: plan.branch, PushMirror: gitPushMirrorURL(name), HeldRef: heldRef,
	}
	handled, status, hmsg := rt.holdIfProtected(ctx, name, hr, name+":"+hash, store.DeployAttemptSourceGitPush, SystemApprovalActor)
	if status != http.StatusAccepted {
		_ = plan.repo.Storer.RemoveReference(plumbing.ReferenceName(heldRef))
	}
	if status != http.StatusAccepted {
		return handled, strings.TrimSpace(hmsg), false
	}
	return true, "Commit " + hash[:7] + " is held: " + strings.TrimSpace(hmsg), true
}

// replayGitPush builds a held push from the push mirror at the pushed commit.
func (rt *Router) replayGitPush(ctx context.Context, name string, req deploy.HeldRequest) error {
	defer rt.dropHeldRef(req)
	ctx = withHeldBuildSettings(ctx, req.BuildSettings)
	if rt.builder == nil {
		return errors.New("builds are not configured on this control plane")
	}
	existing, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	repo, _, release, err := rt.sourceCache.OpenMirror(req.PushMirror)
	if err != nil {
		return fmt.Errorf("open push mirror: %w", err)
	}
	defer release()
	commit, err := repo.CommitObject(plumbing.NewHash(req.CommitSHA))
	if err != nil {
		return errors.New("the held commit is no longer stored, push again")
	}
	buildType, path, base, _ := rt.gitPushBuildConfig(ctx, name, commit)
	treq := triggerBuildRequest{
		RepoURL: req.PushMirror, Ref: req.CommitSHA,
		Build: triggerBuildBuildInput{Type: buildType, Path: path, BaseDirectory: base, StaticSPA: rt.gitPushStaticSPA(ctx, name, buildType)},
	}
	buildReq := rt.manualBuildRequestFor(ctx, name, *existing, treq, buildType)
	rt.applyAppBuildSettings(ctx, name, &buildReq)
	buildReq.ProxyAuthorizer = rt.proxyScopeAuthorizer(name)
	dctx := context.WithValue(ctx, commitMetaKey{}, commitMeta{Branch: req.Branch, Message: pushCommitSubject(commit.Message), Author: commit.Author.Name})
	run := rt.beginManualBuild(dctx, *existing, buildReq, buildType, store.DeployAttemptSourceGitPush, "", "", false)
	run.repoURL, run.ref, run.fromCache = req.PushMirror, req.CommitSHA, true
	var buildErr error
	finish := run.finish
	run.finish = func(err error) {
		finish(err)
		buildErr = err
		if err == nil {
			ref := plumbing.NewHashReference(plumbing.NewBranchReferenceName(req.Branch), plumbing.NewHash(req.CommitSHA))
			if serr := repo.Storer.SetReference(ref); serr != nil {
				rt.logger.Error("api: git push: advance ref failed", slog.String("name", name), slog.String("error", serr.Error()))
			}
		}
	}
	rt.runManualBuild(run)
	return buildErr
}

// dropHeldRef removes the ref keeping a held push alive once it is decided.
func (rt *Router) dropHeldRef(req deploy.HeldRequest) {
	if req.Kind != deploy.HeldKindPush || !strings.HasPrefix(req.HeldRef, heldRefPrefix) {
		return
	}
	repo, _, release, err := rt.sourceCache.OpenMirror(req.PushMirror)
	if err != nil {
		return
	}
	defer release()
	if err := repo.Storer.RemoveReference(plumbing.ReferenceName(req.HeldRef)); err != nil {
		rt.logger.Warn("api: remove held push ref failed", slog.String("error", err.Error()))
	}
}

// heldRequestOf reads the held request saved on an attempt.
func (rt *Router) heldRequestOf(ctx context.Context, attemptID string) (deploy.HeldRequest, bool) {
	var req deploy.HeldRequest
	if rt.deployAttempts == nil || attemptID == "" {
		return req, false
	}
	a, err := rt.deployAttempts.GetDeployAttempt(ctx, attemptID)
	if err != nil || a == nil || json.Unmarshal([]byte(a.HeldRequest), &req) != nil {
		return req, false
	}
	return req, true
}

// hasPendingPushHold reports whether a held push of name still needs the mirror.
func (rt *Router) hasPendingPushHold(ctx context.Context, name string) bool {
	if rt.deployApprovals == nil {
		return false
	}
	pending, err := rt.deployApprovals.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, name)
	if err != nil {
		return true
	}
	for _, a := range pending {
		if req, ok := rt.heldRequestOf(ctx, a.HeldAttemptID); ok && req.Kind == deploy.HeldKindPush {
			return true
		}
	}
	return false
}
