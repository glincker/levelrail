package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/previewnames"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

const (
	sandboxBodyLimit      = 64 << 10
	sandboxStatusBuilding = "building"
	sandboxStatusReady    = "ready"
	sandboxStatusFailed   = "failed"
	sandboxStatusExpired  = "expired"
	auditSandboxCreated   = "sandbox.created"
	auditSandboxExtended  = "sandbox.extended"
	auditSandboxDeleted   = "sandbox.deleted"
	auditSandboxExpired   = "sandbox.expired"
	sandboxSystemActorID  = "sandbox-expiry"
	sandboxSystemActorTag = "Sandbox expiry"
)

var (
	sandboxRefPattern    = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)
	sandboxCommitPattern = lazyre.New(`^[0-9a-fA-F]{7,40}$`)
	sandboxSecretKeys    = []string{gitSourceTokenKey, gitSSHPrivateKey, gitSSHHostKey}
)

// isSandboxCommit treats a 7 to 40 hex ref as a commit and anything else as a branch or tag.
func isSandboxCommit(ref string) bool { return sandboxCommitPattern.MatchString(ref) }

// sandboxStore is the store surface the sandbox handlers need.
type sandboxStore interface {
	SaveSandbox(ctx context.Context, s store.Sandbox) error
	GetSandbox(ctx context.Context, id string) (store.Sandbox, error)
	ListSandboxes(ctx context.Context) ([]store.Sandbox, error)
	SetSandboxExpiry(ctx context.Context, id string, expiresAt int64) error
	SetSandboxStatus(ctx context.Context, id, status string) error
	SetSandboxContents(ctx context.Context, id string, apps, urls []string) error
	DeleteSandbox(ctx context.Context, id string) error
}

func (rt *Router) sandboxes() sandboxStore {
	// ref: add93d522e44
	s, _ := rt.apps.(sandboxStore)
	return s
}

type sandboxCreateRequest struct {
	SourceEnvironmentID string            `json:"source_environment_id,omitempty"`
	SourceApp           string            `json:"source_app,omitempty"`
	Ref                 string            `json:"ref"`
	Name                string            `json:"name,omitempty"`
	TTLSeconds          int               `json:"ttl_seconds,omitempty"`
	Env                 map[string]string `json:"env,omitempty"`
}

type sandboxExtendRequest struct {
	TTLSeconds int `json:"ttl_seconds"`
}

// sandboxResource never carries env override values or secrets.
type sandboxResource struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Kind                string   `json:"kind"`
	Owner               string   `json:"owner"`
	ProjectID           string   `json:"project_id"`
	EnvironmentID       string   `json:"environment_id"`
	SourceEnvironmentID string   `json:"source_environment_id,omitempty"`
	SourceApp           string   `json:"source_app,omitempty"`
	Ref                 string   `json:"ref"`
	Apps                []string `json:"apps"`
	URLs                []string `json:"urls"`
	Status              string   `json:"status"`
	CreatedAt           string   `json:"created_at"`
	ExpiresAt           string   `json:"expires_at"`
}

func toSandboxResource(s store.Sandbox, now time.Time) sandboxResource {
	status := s.Status
	if status == "" || status == "active" {
		status = sandboxStatusReady
	}
	if s.ExpiresAt <= now.Unix() {
		status = sandboxStatusExpired
	}
	return sandboxResource{
		ID: s.ID, Name: s.Name, Kind: store.SandboxKind, Owner: s.OwnerName, ProjectID: s.ProjectID, EnvironmentID: s.EnvironmentID,
		SourceEnvironmentID: s.SourceEnvironmentID, SourceApp: s.SourceApp, Ref: s.Ref,
		Apps: nonNilSlice(s.Apps), URLs: nonNilSlice(s.URLs), Status: status,
		CreatedAt: time.Unix(s.CreatedAt, 0).UTC().Format(time.RFC3339),
		ExpiresAt: time.Unix(s.ExpiresAt, 0).UTC().Format(time.RFC3339),
	}
}

func nonNilSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func (rt *Router) sandboxMaxTTL(ctx context.Context) int {
	return rt.runtimeSettings.Int(ctx, runtimesettings.KeySandboxesMaxTTLSeconds)
}

// sandboxVisible lets the owner and root see a sandbox, nobody else.
func (rt *Router) sandboxVisible(r *http.Request, s store.Sandbox) bool {
	pt, id, _, err := rt.callerPrincipal(r)
	if err != nil {
		return false
	}
	if s.OwnerType == pt && s.OwnerID == id {
		return true
	}
	return rt.callerHasAbility(r, AbilityRoot)
}

func (rt *Router) loadVisibleSandbox(w http.ResponseWriter, r *http.Request) (sandboxStore, store.Sandbox, bool) {
	st := rt.sandboxes()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "sandboxes are not supported by this store")
		return nil, store.Sandbox{}, false
	}
	sb, err := st.GetSandbox(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrSandboxNotFound) || (err == nil && !rt.sandboxVisible(r, sb)) {
		writeError(w, http.StatusNotFound, "sandbox not found")
		return nil, store.Sandbox{}, false
	}
	if err != nil {
		rt.internalError(w, "api: sandbox: load failed", err, slog.String("id", r.PathValue("id")))
		return nil, store.Sandbox{}, false
	}
	return st, sb, true
}

func (rt *Router) auditSandbox(r *http.Request, action string, sb store.Sandbox) {
	if rt.auditLog == nil {
		return
	}
	detail, _ := json.Marshal(map[string]string{"name": sb.Name, "ref": sb.Ref, "source_app": sb.SourceApp, "source_environment_id": sb.SourceEnvironmentID})
	rt.recordDomainLifecycleAudit(r, action, sb.ID, string(detail))
}

// handleCreateSandbox clones an environment or app onto a git ref as a short-lived sandbox with an owner and an expiry.
func (rt *Router) handleCreateSandbox(w http.ResponseWriter, r *http.Request) {
	st := rt.sandboxes()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "sandboxes are not supported by this store")
		return
	}
	var req sandboxCreateRequest
	if !decodeReqLimit(w, r, &req, sandboxBodyLimit) {
		return
	}
	ctx := r.Context()
	if (req.SourceEnvironmentID == "") == (req.SourceApp == "") {
		writeError(w, http.StatusBadRequest, "exactly one of source_environment_id and source_app is required")
		return
	}
	if !sandboxRefPattern.MatchString(req.Ref) || strings.Contains(req.Ref, "..") || strings.HasSuffix(req.Ref, ".lock") {
		writeError(w, http.StatusBadRequest, "ref must be a branch, tag or commit name")
		return
	}
	if isSandboxCommit(req.Ref) {
		req.Ref = strings.ToLower(req.Ref)
	}
	name, err := sandboxName(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	maxTTL := rt.sandboxMaxTTL(ctx)
	ttl := req.TTLSeconds
	if ttl == 0 {
		ttl = min(rt.runtimeSettings.Int(ctx, runtimesettings.KeySandboxesDefaultTTLSeconds), maxTTL)
	}
	if ttl < 1 || ttl > maxTTL {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("ttl_seconds must be between 1 and %d", maxTTL))
		return
	}

	sources, projectID, ok := rt.resolveSandboxSource(w, r, req)
	if !ok {
		return
	}
	for i := range sources {
		rt.dropBindMountsUnlessRoot(r, &sources[i])
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusForbidden, "creating a sandbox needs write on the project"), projectRef(projectID)) {
		return
	}
	pt, ownerID, _, err := rt.callerPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	// A failed freeze or cap lookup refuses the create: nothing may be built on an unreadable gate.
	for _, svc := range sources {
		frozen, why, ferr := rt.freezeCheck(ctx, svc.Name)
		if ferr != nil {
			rt.logger.Warn("api: sandbox: freeze check failed", slog.String("name", svc.Name), slog.String("error", ferr.Error()))
			writeError(w, http.StatusServiceUnavailable, "the deploy freeze could not be checked")
			return
		}
		if frozen {
			writeError(w, http.StatusLocked, "deploy freeze: "+why)
			return
		}
	}
	msg, cerr := rt.sandboxCapReached(ctx, st, pt, ownerID)
	if cerr != nil {
		rt.logger.Warn("api: sandbox: cap check failed", slog.String("error", cerr.Error()))
		writeError(w, http.StatusServiceUnavailable, "the sandbox limit could not be checked")
		return
	}
	if msg != "" {
		writeError(w, http.StatusTooManyRequests, msg)
		return
	}

	newNames := make(map[string]string, len(sources))
	gate := make([]store.DesiredService, 0, len(sources))
	for _, svc := range sources {
		n := previewnames.Label(previewnames.Input{App: svc.Name, Branch: name, Style: previewnames.StyleBranch})
		newNames[svc.Name] = n
		c := cloneDesiredService(svc, n, nil)
		stripCloneVaultRefs(&c)
		c.ProjectID = projectID
		gate = append(gate, c)
	}
	for _, n := range newNames {
		if !rt.refuseDeniedNewName(w, r, n) {
			return
		}
	}
	if !rt.policyGateNewApps(w, r, gate) {
		return
	}
	unlockNames := lockCloneNames(newNames, map[string]clonedStack{})
	defer unlockNames()

	id, err := store.NewSandboxID()
	if err != nil {
		rt.internalError(w, "api: sandbox: generate id failed", err)
		return
	}
	envID, err := randomEnvironmentID()
	if err != nil {
		rt.internalError(w, "api: sandbox: generate environment id failed", err)
		return
	}
	now := time.Now().UTC()
	sb := store.Sandbox{
		ID: id, Name: name, Kind: store.SandboxKind, OwnerType: pt, OwnerID: ownerID, OwnerName: rt.accessActor(r).name,
		ProjectID: projectID, EnvironmentID: envID, SourceEnvironmentID: req.SourceEnvironmentID, SourceApp: req.SourceApp,
		Ref: req.Ref, Status: sandboxStatusReady, CreatedAt: now.Unix(), ExpiresAt: now.Add(time.Duration(ttl) * time.Second).Unix(),
	}
	if err := st.SaveSandbox(ctx, sb); err != nil {
		if errors.Is(err, store.ErrSandboxNameTaken) {
			writeError(w, http.StatusConflict, "a sandbox with this name already exists")
			return
		}
		rt.internalError(w, "api: sandbox: save failed", err, slog.String("id", id))
		return
	}
	fail := func(status int, msg string, cause error) {
		// Teardown takes the same app name locks, so release ours first (unlock is idempotent).
		unlockNames()
		if terr := rt.teardownSandbox(context.WithoutCancel(ctx), sb); terr != nil {
			rt.logger.Warn("api: sandbox: rollback incomplete", slog.String("id", id), slog.String("error", terr.Error()))
		}
		if status == http.StatusInternalServerError {
			rt.internalError(w, "api: sandbox: create failed", cause, slog.String("id", id))
			return
		}
		writeError(w, status, msg)
	}
	sandboxEnv := store.Environment{ID: envID, ProjectID: projectID, Name: "sandbox-" + name, CreatedAt: now.Format(time.RFC3339)}
	if err := rt.saveClonedEnvironment(ctx, req.SourceEnvironmentID, sandboxEnv, false); err != nil {
		fail(http.StatusInternalServerError, "", err)
		return
	}
	domain := rt.previewDomainSetting(ctx)
	var urls, gitApps []string
	for _, svc := range sources {
		newName := newNames[svc.Name]
		var domains []string
		if domain != "" && len(svc.Domains) > 0 {
			label, lerr := rt.assignPreviewLabel(ctx, previewnames.Input{App: svc.Name, Branch: name, Style: previewnames.StyleBranch}, domain, newName)
			if lerr != nil {
				fail(http.StatusInternalServerError, "", lerr)
				return
			}
			host := previewnames.Host(label, domain)
			domains = []string{host}
			urls = append(urls, "https://"+host)
		}
		if _, cerr := rt.cloneOneAppScoped(ctx, svc, newName, clonedStack{}, envID, domains, false, true); cerr != nil {
			// A taken name belongs to someone else's app, so only other failures record the half built clone for rollback.
			if !errors.Is(cerr, errAppNameTaken) {
				sb.Apps = append(sb.Apps, newName)
			}
			status := http.StatusInternalServerError
			var taken *store.ErrDomainTaken
			if errors.Is(cerr, errAppNameTaken) || errors.Is(cerr, errCloneVolumeHeld) || errors.As(cerr, &taken) {
				status = http.StatusConflict
			}
			msg := cerr.Error()
			if taken != nil {
				msg = rt.domainTakenMessage(r, taken)
			}
			fail(status, msg, cerr)
			return
		}
		sb.Apps = append(sb.Apps, newName)
		gitBacked, err := rt.applySandboxOverrides(ctx, svc, newName, req)
		if err != nil {
			fail(http.StatusInternalServerError, "", err)
			return
		}
		if gitBacked {
			gitApps = append(gitApps, newName)
		}
	}
	sb.URLs = urls
	if len(gitApps) > 0 {
		sb.Status = sandboxStatusBuilding
		if err := st.SetSandboxStatus(ctx, id, sb.Status); err != nil {
			fail(http.StatusInternalServerError, "", err)
			return
		}
	}
	if err := st.SetSandboxContents(ctx, id, sb.Apps, sb.URLs); err != nil {
		fail(http.StatusInternalServerError, "", err)
		return
	}
	rt.nudgeReconciler()
	if len(gitApps) > 0 {
		rt.buildSandboxApps(context.WithoutCancel(ctx), st, sb.ID, gitApps, req.Ref)
	}
	rt.auditSandbox(r, auditSandboxCreated, sb)
	writeJSON(w, http.StatusCreated, toSandboxResource(sb, now))
}

// resolveSandboxSource authorizes deploy on the source and returns the apps to clone with their project.
func (rt *Router) resolveSandboxSource(w http.ResponseWriter, r *http.Request, req sandboxCreateRequest) ([]store.DesiredService, string, bool) {
	ctx := r.Context()
	if req.SourceEnvironmentID != "" {
		env, err := rt.environments.GetEnvironment(ctx, req.SourceEnvironmentID)
		if errors.Is(err, store.ErrEnvironmentNotFound) {
			writeError(w, http.StatusNotFound, "environment not found")
			return nil, "", false
		}
		if err != nil {
			rt.internalError(w, "api: sandbox: load environment failed", err, slog.String("id", req.SourceEnvironmentID))
			return nil, "", false
		}
		if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusNotFound, "environment not found"), environmentRef(env.ID)) {
			return nil, "", false
		}
		apps, err := rt.appsInEnvironment(ctx, env)
		if err == nil {
			apps, err = rt.authorizeReadableServices(r, apps)
		}
		if err != nil {
			rt.internalError(w, "api: sandbox: list apps failed", err, slog.String("id", env.ID))
			return nil, "", false
		}
		if len(apps) == 0 {
			writeError(w, http.StatusBadRequest, "the source environment has no apps to clone")
			return nil, "", false
		}
		return apps, env.ProjectID, true
	}
	svc, err := rt.apps.GetDesiredService(ctx, req.SourceApp)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, "", false
	}
	if err != nil {
		rt.internalError(w, "api: sandbox: load app failed", err, slog.String("name", req.SourceApp))
		return nil, "", false
	}
	if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusNotFound, "app not found"), appRef(svc.Name)) {
		return nil, "", false
	}
	if svc.ProjectID == "" {
		writeError(w, http.StatusBadRequest, "the source app belongs to no project, so a sandbox environment cannot be placed")
		return nil, "", false
	}
	return []store.DesiredService{*svc}, svc.ProjectID, true
}

func (rt *Router) sandboxCapReached(ctx context.Context, st sandboxStore, ownerType, ownerID string) (string, error) {
	all, err := st.ListSandboxes(ctx)
	if err != nil {
		return "", fmt.Errorf("list sandboxes: %w", err)
	}
	now := time.Now().Unix()
	total, mine := 0, 0
	for _, s := range all {
		if s.ExpiresAt <= now {
			continue
		}
		total++
		if s.OwnerType == ownerType && s.OwnerID == ownerID {
			mine++
		}
	}
	if limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeySandboxesMaxActiveTotal); limit > 0 && total >= limit {
		return "the control plane already runs the maximum number of sandboxes", nil
	}
	if limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeySandboxesMaxActivePerUser); limit > 0 && mine >= limit {
		return "you already own the maximum number of sandboxes", nil
	}
	return "", nil
}

func sandboxName(req sandboxCreateRequest) (string, error) {
	if req.Name == "" {
		buf := make([]byte, 3)
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("generate sandbox name: %w", err)
		}
		base := previewnames.Slug(req.Ref)
		if len(base) > 24 {
			base = strings.Trim(base[:24], "-")
		}
		if base == "" {
			base = "sbx"
		}
		return base + "-" + hex.EncodeToString(buf), nil
	}
	slug := previewnames.Slug(req.Name)
	if slug == "" || slug != req.Name || len(slug) > 40 {
		return "", errors.New("name must be lowercase letters, digits and hyphens, at most 40 characters")
	}
	return slug, nil
}

// applySandboxOverrides points the clone's git source at the ref and merges plain env overrides.
// Secret-backed keys are never overridden and no value is echoed back. It reports whether the clone has a git source to build.
func (rt *Router) applySandboxOverrides(ctx context.Context, source store.DesiredService, newName string, req sandboxCreateRequest) (bool, error) {
	gitBacked := false
	if rt.gitSources != nil {
		gs, err := rt.gitSources.GetGitSource(ctx, source.Name)
		switch {
		case err == nil && gs != nil:
			c := *gs
			c.ServiceName, c.Branch = newName, req.Ref
			// A copy never inherits the root approval for host bind mounts.
			c.BindMountsApproved = false
			if err := rt.gitSources.SaveGitSourceWithAppAuth(ctx, c, gs.AppAuth); err != nil {
				return false, fmt.Errorf("point git source at ref: %w", err)
			}
			if err := rt.copySandboxGitCredentials(ctx, source.Name, newName); err != nil {
				return false, err
			}
			gitBacked = true
		case err != nil && !errors.Is(err, store.ErrGitSourceNotFound):
			return false, fmt.Errorf("load git source: %w", err)
		}
	}
	if len(req.Env) == 0 {
		return gitBacked, nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, newName)
	if err != nil {
		return false, fmt.Errorf("reload sandbox app: %w", err)
	}
	overlay := func(fresh store.DesiredService) store.DesiredService {
		secretKeys := map[string]bool{}
		for _, ref := range fresh.SecretEnv {
			secretKeys[ref.Name] = true
		}
		env := make(map[string]string, len(fresh.Env)+len(req.Env))
		for k, v := range fresh.Env {
			env[k] = v
		}
		for k, v := range req.Env {
			if !secretKeys[k] {
				env[k] = v
			}
		}
		fresh.Env = env
		return fresh
	}
	if _, err := store.SaveRebased(ctx, overlay(*svc), rt.apps.GetDesiredService, rt.apps.SaveDesiredService, overlay); err != nil {
		return false, fmt.Errorf("apply env overrides: %w", err)
	}
	return gitBacked, nil
}

// copySandboxGitCredentials hands the clone the source app's deploy token and ssh key store to store, so a private repo builds.
// Values are never logged or returned. A connection id travels with the copied git source.
func (rt *Router) copySandboxGitCredentials(ctx context.Context, from, to string) error {
	if rt.gitSourceSecrets == nil {
		return nil
	}
	for _, key := range sandboxSecretKeys {
		ok, err := rt.gitSourceSecrets.Exists(ctx, store.GitSourceSecretsKey(from), key)
		if err != nil {
			return fmt.Errorf("check git credential %s: %w", key, err)
		}
		if !ok {
			continue
		}
		v, err := rt.gitSourceSecrets.Resolve(ctx, store.GitSourceSecretsKey(from), key)
		if err != nil {
			return fmt.Errorf("read git credential %s: %w", key, err)
		}
		if err := rt.gitSourceSecrets.SetValue(ctx, store.GitSourceSecretsKey(to), key, v); err != nil {
			return fmt.Errorf("copy git credential %s: %w", key, err)
		}
	}
	return nil
}

// buildSandboxApps builds the ref for each git-backed clone in the background and records building, ready or failed.
func (rt *Router) buildSandboxApps(ctx context.Context, st sandboxStore, id string, apps []string, ref string) {
	go func() {
		defer safego.RecoverThen("sandbox build", func() {
			if err := st.SetSandboxStatus(context.Background(), id, sandboxStatusFailed); err != nil && !errors.Is(err, store.ErrSandboxNotFound) {
				rt.logger.Warn("api: sandbox status update failed", slog.String("id", id), slog.String("error", err.Error()))
			}
		})
		final := sandboxStatusReady
		for _, app := range apps {
			if err := rt.buildSandboxApp(ctx, app, ref); err != nil {
				rt.logger.Warn("api: sandbox build failed", slog.String("id", id), slog.String("app", app), slog.String("error", err.Error()))
				final = sandboxStatusFailed
			}
		}
		if err := st.SetSandboxStatus(ctx, id, final); err != nil && !errors.Is(err, store.ErrSandboxNotFound) {
			rt.logger.Warn("api: sandbox status update failed", slog.String("id", id), slog.String("error", err.Error()))
		}
	}()
}

// buildSandboxApp deploys the ref through the same git deploy path a manual redeploy uses.
func (rt *Router) buildSandboxApp(ctx context.Context, name, ref string) error {
	if rt.builder == nil || rt.gitSources == nil || rt.gitSourceSecrets == nil {
		return errors.New("git builds are not configured on this control plane")
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil {
		return fmt.Errorf("load git source: %w", err)
	}
	sha := ref
	if !isSandboxCommit(ref) {
		token, terr := rt.resolveGitSourceDeployToken(ctx, name)
		if terr != nil {
			return fmt.Errorf("resolve deploy token: %w", terr)
		}
		if sha, err = rt.resolveBranchSHA(rt.gitAuthCtx(ctx, name, gs.RepoURL), gs.RepoURL, ref, token); err != nil {
			return fmt.Errorf("resolve ref: %w", err)
		}
	}
	ctx = withRefBranch(ctx, ref)
	status, msg := rt.deployFromGitSourceAs(ctx, name, *gs, sha, sha, rt.nextOrder(ctx, name, sha, "", time.Time{}), store.DeployAttemptSourceManual)
	if err := gitDeployError(status, msg); err != nil {
		return fmt.Errorf("deploy status %d: %w", status, err)
	}
	return nil
}

// errSandboxKept marks a teardown that left protected pieces in place; the row stays so a later pass finishes once they are unprotected.
var errSandboxKept = errors.New("sandbox kept")

// sandboxKeptLogged remembers sandboxes the sweeper already warned about.
var sandboxKeptLogged sync.Map

// sandboxBlock says why a sandbox app may not be removed, or "" when it may go. It needs no
// request (the TTL sweeper has none) and a failed lookup blocks, so it never fails open.
func (rt *Router) sandboxBlock(ctx context.Context, svc store.DesiredService, envID string) string {
	// An app moved out of the sandbox environment, or a new app that reused the name, is not the sandbox's to remove.
	if svc.EnvironmentID != envID {
		return "app is no longer in the sandbox environment"
	}
	if st, ok := rt.apps.(appProtectionStore); ok {
		p, err := st.GetAppProtection(ctx, svc.Name)
		if err != nil {
			return "could not check app protection: " + err.Error()
		}
		if p != nil && p.Held {
			return p.Reason
		}
		if p != nil {
			return "app is protected: " + p.Reason
		}
	}
	return ""
}

// teardownSandbox removes every app and the environment the sandbox created, then its row.
// Protected apps or a protected environment are kept and reported; missing pieces are skipped, so a repeat finishes the job.
func (rt *Router) teardownSandbox(ctx context.Context, sb store.Sandbox) error {
	st := rt.sandboxes()
	if st == nil {
		return errors.New("sandbox store unavailable")
	}
	var errs, kept []error
	for _, app := range sb.Apps {
		_, err := rt.deleteAppGuarded(ctx, app, func(cur store.DesiredService) error {
			if reason := rt.sandboxBlock(ctx, cur, sb.EnvironmentID); reason != "" {
				return fmt.Errorf("%w: app %q: %s", errSandboxKept, app, reason)
			}
			return nil
		})
		switch {
		case err == nil, errors.Is(err, store.ErrServiceNotFound):
		case errors.Is(err, errSandboxKept):
			kept = append(kept, err)
		default:
			errs = append(errs, err)
		}
	}
	if len(errs) == 0 && len(kept) == 0 && sb.EnvironmentID != "" {
		env, err := rt.environments.GetEnvironment(ctx, sb.EnvironmentID)
		switch {
		case errors.Is(err, store.ErrEnvironmentNotFound):
		case err != nil:
			errs = append(errs, fmt.Errorf("check environment protection: %w", err))
		case env.Protected:
			kept = append(kept, fmt.Errorf("%w: environment is protected: %s", errSandboxKept, hintDeleteProtected))
		default:
			if err := rt.environments.DeleteEnvironment(ctx, sb.EnvironmentID); err != nil && !errors.Is(err, store.ErrEnvironmentNotFound) {
				errs = append(errs, err)
			}
		}
	}
	if len(errs) > 0 {
		return errors.Join(append(errs, kept...)...)
	}
	rt.nudgeReconciler()
	if len(kept) > 0 {
		return errors.Join(kept...)
	}
	return st.DeleteSandbox(ctx, sb.ID)
}

// handleListSandboxes lists the sandboxes the caller owns, or all of them for root.
func (rt *Router) handleListSandboxes(w http.ResponseWriter, r *http.Request) {
	st := rt.sandboxes()
	if st == nil {
		writeJSON(w, http.StatusOK, []sandboxResource{})
		return
	}
	all, err := st.ListSandboxes(r.Context())
	if err != nil {
		rt.internalError(w, "api: sandbox: list failed", err)
		return
	}
	now := time.Now()
	out := make([]sandboxResource, 0, len(all))
	for _, s := range all {
		if rt.sandboxVisible(r, s) {
			out = append(out, toSandboxResource(s, now))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetSandbox returns one sandbox with its status, URLs and expiry.
func (rt *Router) handleGetSandbox(w http.ResponseWriter, r *http.Request) {
	_, sb, ok := rt.loadVisibleSandbox(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toSandboxResource(sb, time.Now()))
}

// handleExtendSandbox adds ttl_seconds to a sandbox expiry, refused when the remaining lifetime would pass sandboxes.max_ttl_seconds.
func (rt *Router) handleExtendSandbox(w http.ResponseWriter, r *http.Request) {
	st, sb, ok := rt.loadVisibleSandbox(w, r)
	if !ok {
		return
	}
	var req sandboxExtendRequest
	if !decodeReqLimit(w, r, &req, sandboxBodyLimit) {
		return
	}
	if req.TTLSeconds < 1 {
		writeError(w, http.StatusBadRequest, "ttl_seconds must be a positive number")
		return
	}
	now := time.Now()
	if sb.ExpiresAt <= now.Unix() {
		writeError(w, http.StatusConflict, "sandbox has expired")
		return
	}
	maxTTL := rt.sandboxMaxTTL(r.Context())
	newExpiry := sb.ExpiresAt + int64(req.TTLSeconds)
	if newExpiry-now.Unix() > int64(maxTTL) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("a sandbox may live at most %d seconds from now", maxTTL))
		return
	}
	if err := st.SetSandboxExpiry(r.Context(), sb.ID, newExpiry); err != nil {
		rt.internalError(w, "api: sandbox: extend failed", err, slog.String("id", sb.ID))
		return
	}
	sb.ExpiresAt = newExpiry
	rt.auditSandbox(r, auditSandboxExtended, sb)
	writeJSON(w, http.StatusOK, toSandboxResource(sb, now))
}

// handleDeleteSandbox tears down a sandbox and everything it created.
func (rt *Router) handleDeleteSandbox(w http.ResponseWriter, r *http.Request) {
	_, sb, ok := rt.loadVisibleSandbox(w, r)
	if !ok {
		return
	}
	if err := rt.teardownSandbox(r.Context(), sb); err != nil {
		if errors.Is(err, errSandboxKept) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		rt.internalError(w, "api: sandbox: teardown failed", err, slog.String("id", sb.ID))
		return
	}
	rt.auditSandbox(r, auditSandboxDeleted, sb)
	w.WriteHeader(http.StatusNoContent)
}

// SweepSandboxes tears down every expired sandbox. A failed teardown keeps its row for the next pass.
func (rt *Router) SweepSandboxes(ctx context.Context, now time.Time) (int, error) {
	st := rt.sandboxes()
	if st == nil {
		return 0, nil
	}
	all, err := st.ListSandboxes(ctx)
	if err != nil {
		return 0, err
	}
	reaped := 0
	for _, sb := range all {
		if sb.ExpiresAt > now.Unix() {
			continue
		}
		if err := rt.teardownSandbox(ctx, sb); err != nil {
			// A kept sandbox is retried every pass; warn only the first time.
			if _, seen := sandboxKeptLogged.LoadOrStore(sb.ID, true); !seen || !errors.Is(err, errSandboxKept) {
				rt.logger.Warn("api: sandbox expiry teardown failed", slog.String("id", sb.ID), slog.String("error", err.Error()))
			}
			continue
		}
		sandboxKeptLogged.Delete(sb.ID)
		reaped++
		rt.auditSandboxExpiry(ctx, sb, now)
	}
	return reaped, nil
}

func (rt *Router) auditSandboxExpiry(ctx context.Context, sb store.Sandbox, at time.Time) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	detail, _ := json.Marshal(map[string]string{"name": sb.Name, "reason": "ttl"})
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: sandboxSystemActorID, ActorName: sandboxSystemActorTag,
		Ability: AbilityDeploy, Method: auditMethodEvent, Path: "/api/v1/sandboxes/" + sb.ID, StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(at), ClientKind: auditClientKindSystem, Action: auditSandboxExpired, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: save sandbox expiry audit entry", slog.String("id", sb.ID), slog.String("error", err.Error()))
	}
}

// failInterruptedSandboxBuilds marks builds cut off by a restart as failed; expired rows are left to the sweep.
func (rt *Router) failInterruptedSandboxBuilds(ctx context.Context) {
	st := rt.sandboxes()
	if st == nil {
		return
	}
	all, err := st.ListSandboxes(ctx)
	if err != nil {
		rt.logger.Warn("api: sandbox: list interrupted builds failed", slog.String("error", err.Error()))
		return
	}
	now, failed := time.Now().Unix(), 0
	for _, sb := range all {
		if sb.Status != sandboxStatusBuilding || sb.CreatedAt >= processStartedAt.Unix() || sb.ExpiresAt <= now {
			continue
		}
		if err := st.SetSandboxStatus(ctx, sb.ID, sandboxStatusFailed); err != nil {
			if !errors.Is(err, store.ErrSandboxNotFound) {
				rt.logger.Warn("api: sandbox status update failed", slog.String("id", sb.ID), slog.String("error", err.Error()))
			}
			continue
		}
		failed++
	}
	if failed > 0 {
		rt.logger.Info("api: marked interrupted sandbox builds failed", slog.Int("count", failed))
	}
}

// StartSandboxSweeper runs SweepSandboxes until ctx ends, re-reading the interval setting before every pass.
func (rt *Router) StartSandboxSweeper(ctx context.Context) {
	var arm func()
	arm = func() {
		if ctx.Err() != nil {
			return
		}
		every := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeySandboxesSweepIntervalSecs)) * time.Second
		if every <= 0 {
			every = time.Minute
		}
		t := time.AfterFunc(every, func() {
			if n, err := rt.SweepSandboxes(ctx, time.Now()); err != nil {
				rt.logger.Warn("api: sandbox expiry sweep failed", slog.String("error", err.Error()))
			} else if n > 0 {
				rt.logger.Info("api: removed expired sandboxes", slog.Int("removed", n))
			}
			arm()
		})
		context.AfterFunc(ctx, func() { t.Stop() })
	}
	rt.failInterruptedSandboxBuilds(ctx)
	arm()
}
