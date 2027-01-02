package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

// protectedEnvironmentOf returns the environment a service lives in; found means deploys
// there wait for approval. Read env.Protected for rules only a protected environment has.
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
	return e, rt.deployNeedsApproval(ctx, e), nil
}

// refuseIfProtectedEnvironment stops a direct write to what runs in a protected
// environment, so the change goes through the approval flow instead. hint says
// which path does take approval. true means a response was written.
func (rt *Router) refuseIfProtectedEnvironment(w http.ResponseWriter, r *http.Request, name, hint string) bool {
	env, protected, err := rt.protectedEnvironmentOf(r.Context(), name)
	if err != nil {
		rt.logger.Error("api: check protected environment failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusServiceUnavailable, "could not check whether this app needs deploy approval, retry later")
		return true
	}
	// Volume data is not a deploy, so only a protected environment locks it.
	if protected && (env.Protected || hint != hintVolumeDataProtected) {
		writeError(w, http.StatusConflict, approvalStateText(env)+hint)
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
	hintFolderPreviewProtected   = "folder previews are not allowed, open a pull request instead"
	hintImagePreviewProtected    = "image previews are not allowed, " + hintDeployThroughApproval
	hintTrafficShiftProtected    = "roll the new image out with POST /api/v1/apps/{name}/deploys, which goes through approval"
)

// composeProtectedGate holds a compose deploy into a protected environment as
// an approval request. Options a replay cannot carry safely are refused instead.
func (rt *Router) composeProtectedGate(w http.ResponseWriter, r *http.Request, name string, body []byte, opts composeDeployOpts, bindMounts bool) bool {
	// noCaller is the git path, held upstream by holdIfProtected before it gets here.
	if opts.approved || opts.noCaller {
		return true
	}
	env, protected, err := rt.protectedEnvironmentOf(r.Context(), name)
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
		writeError(w, http.StatusConflict, approvalStateText(env)+hintComposeThroughApproval)
		return false
	}
	sealed, err := rt.sealHeldVariables(name, heldComposeVariables(opts))
	if err != nil {
		rt.logger.Error("api: seal held compose variables failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusServiceUnavailable, "the variables could not be encrypted for approval, set them in the app's env and deploy without them")
		return false
	}
	var choices json.RawMessage
	if len(opts.choices) > 0 {
		if choices, err = json.Marshal(opts.choices); err != nil {
			rt.internalError(w, "api: hold compose: encode port choices failed", err, slog.String("name", name))
			return false
		}
	}
	hr := deploy.HeldRequest{
		PortChoices: choices,
		Kind:        deploy.HeldKindCompose, Compose: string(body), ComposeSource: opts.source, TemplateID: opts.templateID,
		Profiles: opts.profiles, CapGrants: opts.capGrants, DropUngrantedCaps: opts.dropUngrantedCaps, AllowBindMounts: bindMounts,
		ComposeVariablesSealed: sealed,
	}
	actor := ApprovalActor{Type: actorType, ID: actorID, Name: actorName}
	approvalID, status, msg := rt.holdResolvedProtected(r.Context(), env, name, hr, name+":compose", store.DeployAttemptSourceCompose, actor, time.Time{})
	msg = strings.TrimSpace(msg)
	if status != http.StatusAccepted {
		writeError(w, status, msg)
		return false
	}
	writeJSON(w, http.StatusAccepted, heldActionResponse{Held: true, ApprovalID: approvalID, Status: "held", Message: msg})
	return false
}

// heldSavedPrefix marks a base revision value in a sealed hold; no variable name can hold a colon.
const heldSavedPrefix = "saved:"

// heldComposeVariables joins the supplied and the saved values, which a replay must not treat alike.
func heldComposeVariables(opts composeDeployOpts) map[string]string {
	out := maps.Clone(opts.variables)
	for k, v := range opts.saved {
		if out == nil {
			out = map[string]string{}
		}
		out[heldSavedPrefix+k] = v
	}
	return out
}

func splitHeldComposeVariables(held map[string]string) (variables, saved map[string]string) {
	variables, saved = map[string]string{}, map[string]string{}
	for k, v := range held {
		if name, ok := strings.CutPrefix(k, heldSavedPrefix); ok {
			saved[name] = v
			continue
		}
		variables[k] = v
	}
	return variables, saved
}

// sealHeldVariables encrypts the ${VAR} values a compose hold stores. It fails without a master key, so
// they are never saved in plain text.
func (rt *Router) sealHeldVariables(app string, vars map[string]string) ([]byte, error) {
	if len(vars) == 0 {
		return nil, nil
	}
	if err := secrets.AppNamespace(app); err != nil {
		return nil, err
	}
	sealer, ok := rt.secrets.(envSnapshotSealer)
	if !ok {
		return nil, errors.New("secrets are not configured")
	}
	blob, err := sealer.SealEnvRevision(app, vars)
	if err == nil && blob == nil {
		err = errors.New("no master key")
	}
	return blob, err
}

func (rt *Router) openHeldVariables(app string, blob []byte) (map[string]string, error) {
	if len(blob) == 0 {
		return nil, nil
	}
	if err := secrets.AppNamespace(app); err != nil {
		return nil, err
	}
	sealer, ok := rt.secrets.(envSnapshotSealer)
	if !ok {
		return nil, errors.New("secrets are not configured")
	}
	return sealer.OpenEnvRevision(app, blob)
}

// heldBuildBodyKey names the queued build body inside its sealed blob.
const heldBuildBodyKey = "body"

// sealHeldBuildArgs encrypts the trigger build args and a queued build's body before req is stored. Without a
// master key they stay plain, so builds keep working there; the store still clears them once the attempt is final.
func (rt *Router) sealHeldBuildArgs(app string, req deploy.HeldRequest) (deploy.HeldRequest, error) {
	sealer, ok := rt.secrets.(envSnapshotSealer)
	if !ok {
		return req, nil
	}
	if len(req.BuildArgs) > 0 || len(req.Build) > 0 {
		if err := secrets.AppNamespace(app); err != nil {
			return req, fmt.Errorf("seal held build: %w", err)
		}
	}
	if len(req.BuildArgs) > 0 {
		blob, err := sealer.SealEnvRevision(app, req.BuildArgs)
		if err != nil {
			return req, fmt.Errorf("seal held build args: %w", err)
		}
		if blob != nil {
			req.BuildArgs, req.BuildArgsSealed = nil, blob
		}
	}
	if len(req.Build) > 0 {
		blob, err := sealer.SealEnvRevision(app, map[string]string{heldBuildBodyKey: string(req.Build)})
		if err != nil {
			return req, fmt.Errorf("seal queued build body: %w", err)
		}
		if blob != nil {
			req.Build, req.BuildSealed = nil, blob
		}
	}
	return req, nil
}

// openHeldBuildArgs is the reverse of sealHeldBuildArgs. A request stored in plain text passes through.
func (rt *Router) openHeldBuildArgs(app string, req deploy.HeldRequest) (deploy.HeldRequest, error) {
	if len(req.BuildArgsSealed) > 0 {
		args, err := rt.openHeldVariables(app, req.BuildArgsSealed)
		if err != nil {
			return req, fmt.Errorf("open held build args: %w", err)
		}
		req.BuildArgs, req.BuildArgsSealed = args, nil
	}
	if len(req.BuildSealed) > 0 {
		body, err := rt.openHeldVariables(app, req.BuildSealed)
		if err != nil {
			return req, fmt.Errorf("open queued build body: %w", err)
		}
		req.Build, req.BuildSealed = json.RawMessage(body[heldBuildBodyKey]), nil
	}
	return req, nil
}

func heldPortChoices(raw json.RawMessage) ([]compose.PortChoice, error) {
	var out []compose.PortChoice
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, fmt.Errorf("decode held port choices: %w", err)
		}
	}
	return out, nil
}

// portChoiceSummary says in one line each what held port choices would do.
func portChoiceSummary(raw json.RawMessage) []string {
	choices, err := heldPortChoices(raw)
	if err != nil {
		return []string{"port choices that could not be read"}
	}
	out := make([]string, 0, len(choices))
	for _, c := range choices {
		line := fmt.Sprintf("%s %d/%s %s", c.Service, c.ContainerPort, c.Protocol, c.Mode)
		if c.HostPort != 0 {
			line += fmt.Sprintf(" host port %d", c.HostPort)
		}
		if c.Bind != "" {
			line += " " + c.Bind
		}
		if c.Domain != "" {
			line += " " + c.Domain
		}
		out = append(out, line)
	}
	return out
}

// replayHeldCompose deploys an approved compose hold exactly as it was held.
func (rt *Router) replayHeldCompose(ctx context.Context, name, attemptID string, req deploy.HeldRequest) error {
	held, err := rt.openHeldVariables(name, req.ComposeVariablesSealed)
	if err != nil {
		return fmt.Errorf("open held compose variables: %w", err)
	}
	variables, saved := splitHeldComposeVariables(held)
	choices, err := heldPortChoices(req.PortChoices)
	if err != nil {
		return err
	}
	if err := rt.cancels.Commit(attemptID); err != nil {
		return err
	}
	hreq := httptest.NewRequestWithContext(withSystemDeploy(ctx), http.MethodPost, "/api/v1/apps/"+url.PathEscape(name)+"/compose", nil)
	rec := httptest.NewRecorder()
	_, ok := rt.lockedComposeDeploy(rec, hreq, name, []byte(req.Compose), composeDeployOpts{
		profiles: req.Profiles, source: req.ComposeSource, templateID: req.TemplateID, capGrants: req.CapGrants,
		dropUngrantedCaps: req.DropUngrantedCaps, actor: "approval:" + attemptID, approved: true, allowBindMounts: req.AllowBindMounts,
		variables: variables, saved: saved, choices: choices, choicesApproved: true,
	})
	if !ok {
		return errors.New("compose deploy refused: " + importErrorText(rec.Body.Bytes()))
	}
	rt.changes.Publish(changeCompose, name)
	return nil
}

const protectionUnreadableMessage = "deferred: environment protection could not be checked, retry later\n"

// holdIfProtected parks an automatic deploy for approval before any build
// starts. handled is false when the environment is not protected, so callers
// proceed exactly as before.
func (rt *Router) holdIfProtected(ctx context.Context, name string, hr deploy.HeldRequest, image, source string, actor ApprovalActor) (handled bool, status int, msg string) {
	env, protected, err := rt.protectedEnvironmentOf(ctx, name)
	if err != nil {
		rt.logger.Error("api: check environment protection failed", slog.String("name", name), slog.String("error", err.Error()))
		return true, http.StatusServiceUnavailable, protectionUnreadableMessage
	}
	if !protected {
		return false, 0, ""
	}
	_, status, msg = rt.holdResolvedProtected(ctx, env, name, hr, image, source, actor, time.Time{})
	return true, status, msg
}

// holdResolvedProtected parks for approval using an environment the caller already read as protected,
// so one read decides both the gate and the hold.
func (rt *Router) holdResolvedProtected(ctx context.Context, env store.Environment, name string, hr deploy.HeldRequest, image, source string, actor ApprovalActor, supersedeBefore time.Time) (approvalID string, status int, msg string) {
	var barred []string
	if hr.Kind == deploy.HeldKindGit || hr.Kind == deploy.HeldKindPush {
		// Read before older holds expire, so a failed read leaves them decidable.
		profiles, err := rt.repoDeployProfiles(ctx, name)
		if err != nil {
			rt.logger.Error("api: hold protected deploy: load compose profiles failed", slog.String("name", name), slog.String("error", err.Error()))
			return "", http.StatusServiceUnavailable, "deferred: the compose profiles could not be read, retry later\n"
		}
		hr.Profiles = profiles
		if hr.Kind == deploy.HeldKindGit {
			// A path that cannot be read stays empty, and the approved replay then refuses.
			hr.ComposePath = rt.connectedComposePath(ctx, name)
		}
		barred, err = rt.composeChangersOf(ctx, name, hr)
		if err != nil {
			rt.logger.Error("api: hold protected deploy: load compose changes failed", slog.String("name", name), slog.String("error", err.Error()))
			return "", http.StatusServiceUnavailable, "deferred: the last compose changes could not be read, retry later\n"
		}
	}
	rt.supersedeHeldDeploysBefore(ctx, name, supersedeBefore)
	hr.BuildSettings = rt.snapshotBuildSettings(ctx, name)
	id, err := rt.HoldForApproval(ctx, env, name, image, source, hr, actor, barred...)
	if err != nil {
		rt.logger.Error("api: hold protected deploy failed", slog.String("name", name), slog.String("error", err.Error()))
		return "", http.StatusServiceUnavailable, "deferred: the deploy could not be parked for approval, retry later\n"
	}
	state := "is protected"
	if !env.Protected {
		state = "needs a second approval"
	}
	what := "the deploy"
	if hr.ComposePath != "" {
		what += " of " + hr.ComposePath
	}
	if len(hr.Profiles) > 0 {
		what += " with profiles " + strings.Join(hr.Profiles, ", ")
	}
	if summary := portChoiceSummary(hr.PortChoices); len(summary) > 0 {
		what += " with port choices " + strings.Join(summary, ", ")
	}
	return id, http.StatusAccepted, fmt.Sprintf("held: environment %q %s, %s awaits approval %s\n", env.Name, state, what, id)
}

// newerPendingHold reports whether a pending replay approval for name was filed after since.
func (rt *Router) newerPendingHold(ctx context.Context, name string, since time.Time) (bool, error) {
	if rt.deployApprovals == nil {
		return false, nil
	}
	pending, err := rt.deployApprovals.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, name)
	if err != nil {
		return false, err
	}
	for _, a := range pending {
		if a.Action != store.DeployApprovalActionReplay || a.HeldAttemptID == "" {
			continue
		}
		if t, perr := time.Parse(time.RFC3339Nano, a.CreatedAt); perr != nil || t.After(since) {
			// An unreadable stamp is treated as newer, so an older release never expires it.
			return true, nil
		}
	}
	return false, nil
}

// supersedeHeldDeploys expires pending replay approvals for name so only the
// newest hold stays decidable.
func (rt *Router) supersedeHeldDeploys(ctx context.Context, name string) {
	rt.supersedeHeldDeploysBefore(ctx, name, time.Time{})
}

// supersedeHeldDeploysBefore skips approvals filed after before, unless before is zero.
func (rt *Router) supersedeHeldDeploysBefore(ctx context.Context, name string, before time.Time) {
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
		if t, perr := time.Parse(time.RFC3339Nano, a.CreatedAt); !before.IsZero() && (perr != nil || t.After(before)) {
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
		return "", errors.New(gitErrorText(fmt.Errorf("resolve deploy token: %w", err), gs.RepoURL, ""))
	}
	sha, err := rt.resolveBranchSHA(rt.gitAuthCtx(ctx, name, gs.RepoURL), gs.RepoURL, branch, token)
	if err != nil {
		return "", errors.New(gitErrorText(fmt.Errorf("resolve latest commit: %w", err), gs.RepoURL, token))
	}
	return sha, nil
}

// resolveTagSHAFunc is a seam so tests need no network.
type resolveTagSHAFunc func(ctx context.Context, repoURL, tag, token string) (string, error)

// errReleaseTagNotFound separates a deleted tag from a transient lookup failure.
var errReleaseTagNotFound = errors.New("tag not found")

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
		return "", fmt.Errorf("%w: %q", errReleaseTagNotFound, tag)
	}
	return plain, nil
}

func (rt *Router) pinTagSHA(ctx context.Context, name, repoURL, tag string) (string, error) {
	token, _, err := rt.deployCredentialAt(ctx, name, repoURL)
	if err != nil {
		return "", fmt.Errorf("resolve deploy token: %w", err)
	}
	return resolveTagSHA(rt.gitAuthCtx(ctx, name, repoURL), repoURL, tag, token)
}

// holdGitPush parks a validated push on a protected app. The pushed commit is
// kept under a held ref, so a later push or the quota reset cannot drop it
// before the hold is decided. composePath is the file a compose app deploys, empty for any other app.
// handled is false for an unprotected app.
func (rt *Router) holdGitPush(ctx context.Context, name string, plan *gitPushPlan, composePath string) (handled bool, msg string, parked bool) {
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
		Before: plan.cmd.Old.String(), Branch: plan.branch, PushMirror: gitPushMirrorURL(name), HeldRef: heldRef,
		ComposePath: composePath,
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

// replayGitPush builds a held push from the push mirror at the pushed commit. After a restart it only finishes the
// refs when a's earlier run already finished its deploy.
func (rt *Router) replayGitPush(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest) error {
	name := a.ServiceName
	defer rt.dropHeldRef(req)
	ctx = withReplayAttempt(withHeldBuildSettings(ctx, req.BuildSettings), a.ID)
	if rt.builder == nil {
		return errors.New("builds are not configured on this control plane")
	}
	existing, err := rt.apps.GetDesiredService(ctx, name)
	isCompose := errors.Is(err, store.ErrServiceNotFound)
	if isCompose {
		_, err = rt.composeMembers(ctx, name)
	}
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
	if a.ReplayDone() {
		moved, serr := advancePushedBranch(repo, req.Branch, commit, plumbing.NewHash(req.Before))
		if serr != nil {
			rt.logger.Error("api: git push: advance ref failed", slog.String("name", name), slog.String("error", serr.Error()))
		} else if !moved {
			rt.logger.Warn("api: git push: branch moved on since the push, ref left as is", slog.String("name", name),
				slog.String("branch", req.Branch), slog.String("commit", req.CommitSHA))
		}
		return nil
	}
	if isCompose != (req.ComposePath != "") {
		return errors.New("the approval does not name what this app deploys now, push again")
	}
	if isCompose {
		return rt.replayComposePush(ctx, a, req, repo, commit)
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
		if err == nil {
			// Both come before the row settles, so a restart in between still advances the branch.
			rt.markReplayDone(context.WithoutCancel(ctx), a.ID)
			// What just deployed is the branch, also after an approved force push.
			if serr := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(req.Branch), commit.Hash)); serr != nil {
				rt.logger.Error("api: git push: advance ref failed", slog.String("name", name), slog.String("error", serr.Error()))
			}
		}
		finish(err)
		buildErr = err
	}
	rt.runManualBuild(run)
	return buildErr
}

// advancePushedBranch moves branch to commit for a push whose deploy already finished. It moves forward, or anywhere
// when the branch is still at before, the head the push replaced. Newer or unrelated work stays put (moved is false).
func advancePushedBranch(repo *git.Repository, branch string, commit *object.Commit, before plumbing.Hash) (moved bool, err error) {
	name := plumbing.NewBranchReferenceName(branch)
	next := plumbing.NewHashReference(name, commit.Hash)
	cur, err := repo.Reference(name, true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return true, repo.Storer.SetReference(next)
	}
	if err != nil {
		return false, err
	}
	if cur.Hash() != before {
		old, err := repo.CommitObject(cur.Hash())
		if err != nil {
			return false, fmt.Errorf("load current branch head: %w", err)
		}
		if ok, err := old.IsAncestor(commit); err != nil || !ok {
			return false, err
		}
	}
	return true, repo.Storer.CheckAndSetReference(next, cur)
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
