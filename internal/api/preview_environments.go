package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploycontext"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// PreviewEnvironmentStore is the store surface preview environment
// webhook handling and its HTTP routes (preview_environments_handlers.go)
// need. *store.DB satisfies this structurally.
type PreviewEnvironmentStore interface {
	SavePreviewEnvironment(ctx context.Context, p store.PreviewEnvironment) error
	UpdatePreviewEnvironment(ctx context.Context, p store.PreviewEnvironment) error
	GetPreviewEnvironmentByAppAndPR(ctx context.Context, appName string, prNumber int) (*store.PreviewEnvironment, error)
	ListPreviewEnvironmentsByApp(ctx context.Context, appName string) ([]store.PreviewEnvironment, error)
	ListPreviewEnvironmentsByAppPage(ctx context.Context, appName string, limit, offset int) ([]store.PreviewEnvironment, error)
	CountPreviewEnvironmentsByApp(ctx context.Context, appName string) (int, error)
	DeletePreviewEnvironment(ctx context.Context, id string) error
	ListStalePreviewEnvironments(ctx context.Context, cutoff time.Time) ([]store.PreviewEnvironment, error)
	ListPreviewEnvironments(ctx context.Context) ([]store.PreviewEnvironment, error)
	SetPreviewEnvironmentCommentID(ctx context.Context, id string, commentID int64) error
	SetPreviewEnvironmentExtendedUntil(ctx context.Context, id, until string) error
	GetPreviewAppSettings(ctx context.Context, appName string) (store.PreviewAppSettings, error)
	ListPreviewAppSettings(ctx context.Context) (map[string]store.PreviewAppSettings, error)
	GatedDomains(ctx context.Context, domains []string) (map[string]bool, error)
	SavePreviewAppSettings(ctx context.Context, s store.PreviewAppSettings) error
	SaveDatabaseSeedGrant(ctx context.Context, g store.DatabaseSeedGrant) error
	GetDatabaseSeedGrant(ctx context.Context, appName, databaseName string) (store.DatabaseSeedGrant, error)

	// The PR env override methods back per-pull-request env overrides
	// (preview_pr_env.go), removed with the preview.
	SetPRPreviewEnvOverride(ctx context.Context, serviceName string, prNumber int, key, value string, secret bool) (string, error)
	ListPRPreviewEnvOverrides(ctx context.Context, serviceName string, prNumber int) ([]store.PRPreviewEnvOverride, error)
	DeletePRPreviewEnvOverride(ctx context.Context, serviceName string, prNumber int, id string) error
	DeleteAllPRPreviewEnvOverrides(ctx context.Context, serviceName string, prNumber int) error
	AddPreviewPendingVolumes(ctx context.Context, previewAppID string, names []string) error
	ListPreviewPendingVolumes(ctx context.Context, previewAppID string) ([]string, error)
	ClearPreviewPendingVolumes(ctx context.Context, previewAppID string) error

	// SavePreviewEphemeralDatabase through DeletePreviewEphemeralDatabase
	// back the ephemeralInPreviews lifecycle
	// (preview_environments_databases.go): provisioning a preview-scoped
	// database instance, listing them for the API's own status surface,
	// and tearing them down alongside the preview that owns them.
	SavePreviewEphemeralDatabase(ctx context.Context, p store.PreviewEphemeralDatabase) error
	GetPreviewEphemeralDatabaseByPreviewAndKey(ctx context.Context, previewEnvironmentID, sourceKey string) (*store.PreviewEphemeralDatabase, error)
	ListOwnedEphemeralDatabaseNames(ctx context.Context) ([]string, error)
	ListPreviewEphemeralDatabasesByPreview(ctx context.Context, previewEnvironmentID string) ([]store.PreviewEphemeralDatabase, error)
	UpdatePreviewEphemeralDatabaseStatus(ctx context.Context, id, status, statusReason, updatedAt string) error
	DeletePreviewEphemeralDatabase(ctx context.Context, id string) error

	// SavePreviewDatabaseIsolation through DeletePreviewDatabaseIsolation
	// back the isolatedInPreviews lifecycle
	// (preview_environments_database_isolation.go): an isolated Postgres
	// role on an existing database, one per (preview, sourceKey).
	SavePreviewDatabaseIsolation(ctx context.Context, p store.PreviewDatabaseIsolation) error
	GetPreviewDatabaseIsolationByPreviewAndKey(ctx context.Context, previewEnvironmentID, sourceKey string) (*store.PreviewDatabaseIsolation, error)
	ListPreviewDatabaseIsolationsByPreview(ctx context.Context, previewEnvironmentID string) ([]store.PreviewDatabaseIsolation, error)
	UpdatePreviewDatabaseIsolationStatus(ctx context.Context, id, status, statusReason, updatedAt string) error
	DeletePreviewDatabaseIsolation(ctx context.Context, id string) error
}

// previewAppName is the naming scheme every preview deploys under. Every
// service inside it (a plain single service, or a "<previewAppName>-<key>"
// fan-out per DeploySpec's own convention) derives from this one name, so
// it's collision-free the same way store.App.Name's own UNIQUE
// constraint already guarantees for every other app.
func previewAppName(appName string, prNumber int) string {
	return fmt.Sprintf("%s-pr-%d", appName, prNumber)
}

// handlePullRequestWebhookEvent is handleGitPushWebhook's pull-request
// counterpart: routes an opened/synchronize event to
// deployPreviewEnvironment and a closed event (merged or not, same
// teardown either way) to teardownPullRequestPreview. gs.PreviewEnabled
// gates the whole thing, off by default: a GitLab, Bitbucket, or Gitea
// source's webhook is registered with merge-request/pull-request events
// unconditionally (gitlabapp.CreateProjectWebhook,
// bitbucketapp.CreateRepoWebhook, giteaapp.CreateRepoWebhook), regardless
// of whether the app has opted into previews, so this check is what
// actually makes the feature opt-in for those providers.
func (rt *Router) handlePullRequestWebhookEvent(ctx context.Context, appName string, gs store.GitSource, ev webhook.PullRequestEvent) (status int, message string) {
	if !gs.PreviewEnabled {
		return http.StatusOK, fmt.Sprintf("ignored: preview environments are not enabled for %q\n", appName)
	}

	targetBranch := gs.Branch
	if targetBranch == "" {
		targetBranch = webhook.DefaultBranch
	}
	settings := rt.previewSettings(ctx, appName)

	// Before the branch filters: a retarget or a filter change must not leave a closed PR's preview running.
	if ev.Action == webhook.PullRequestClosed {
		rt.notePreviewClosed(previewAppName(appName, ev.Number), ev.UpdatedAt)
		status, message := rt.teardownPullRequestPreview(ctx, appName, ev.Number)
		if status < http.StatusBadRequest {
			rt.deactivateForgeDeployments(ctx, appName, gs, previewScope(ev.Number))
		}
		return status, message
	}

	// Editing or labeling a closed pull request must not bring its preview back.
	if ev.Ended {
		return http.StatusOK, fmt.Sprintf("ignored: pull request #%d is closed, no preview is built\n", ev.Number)
	}

	if msg := previewBranchFilterMessage(settings, targetBranch, ev); msg != "" {
		return http.StatusOK, msg
	}

	if ev.Draft && rt.previewSkipDrafts(ctx) {
		return http.StatusOK, fmt.Sprintf("ignored: pull request #%d is a draft, previews build once it is ready for review\n", ev.Number)
	}

	if msg := rt.previewTriggerMessage(ctx, settings, ev); msg != "" {
		return http.StatusOK, msg
	}

	if msg := rt.unwatchedPreviewMessage(ctx, appName, gs, ev); msg != "" {
		return http.StatusOK, msg
	}

	if msg := rt.unchangedPreviewMessage(ctx, appName, ev); msg != "" {
		return http.StatusOK, msg
	}

	if rt.builder == nil {
		return http.StatusNotImplemented, "git push deploys are not configured on this control plane\n"
	}
	return rt.deployPreviewEnvironment(ctx, appName, gs, ev, false)
}

// unchangedPreviewMessage skips an update with no new commit (a title or label edit) while the
// preview is healthy. Replays and explicit redeploys still build.
func (rt *Router) unchangedPreviewMessage(ctx context.Context, appName string, ev webhook.PullRequestEvent) string {
	if ev.Action != webhook.PullRequestSynchronize || isWebhookReplay(ctx) {
		return ""
	}
	p, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, appName, ev.Number)
	if err != nil || p.Status != store.PreviewStatusActive || p.HeadSHA != ev.HeadSHA {
		return ""
	}
	return fmt.Sprintf("ignored: pull request #%d has no new commit, the preview is up to date\n", ev.Number)
}

// deployPreviewEnvironment gates a pull request event (fork approval,
// concurrency cap), then deploys the PR's head commit under previewAppName
// and records the outcome. A failure at any step marks the row Failed with a
// reason rather than leaving it stuck Deploying; a domain collision
// specifically does not fail the whole preview (see deployPreviewSingle),
// since a reachable preview with no vanity domain is more useful than no
// preview at all. approved lets one operator-approved fork PR through the
// fork gate.
func (rt *Router) deployPreviewEnvironment(ctx context.Context, appName string, gs store.GitSource, ev webhook.PullRequestEvent, approved bool) (int, string) {
	envURL := ""
	d, hostErr := rt.previewDomainForBranch(ctx, appName, ev.Number, ev.HeadRef)
	if d != "" {
		envURL = rt.publicHTTPSURL(ctx, d)
	}
	dep := rt.beginForgeDeployment(ctx, appName, gs, ev.HeadSHA, forgeEnvPreview, previewScope(ev.Number), envURL)
	status, message := rt.deployPreviewEnvironmentInner(ctx, appName, gs, ev, approved, previewHostChoice{Host: d, Err: hostErr})
	dep.finish(ctx, deploymentStateFor(status, message), strings.TrimSpace(message))
	return status, message
}

func (rt *Router) deployPreviewEnvironmentInner(ctx context.Context, appName string, gs store.GitSource, ev webhook.PullRequestEvent, approved bool, choice previewHostChoice) (int, string) {
	previewName := previewAppName(appName, ev.Number)
	started := time.Now()

	// Deliveries for one PR run one at a time so they cannot restore into or tear down each other's database.
	defer rt.previewDeployLocks.lock(previewName)()

	preview, done, status, message := rt.beginPreview(ctx, appName, gs, ev, approved)
	if done {
		return status, message
	}

	if choice.Err != nil {
		rt.finishPreviewFailed(ctx, gs, preview, "no preview host could be assigned: "+choice.Err.Error())
		return http.StatusInternalServerError, "deploy failed\n"
	}
	// A saved host outside the current preview domain is replaced, so its records go first.
	if pd := rt.previewDomainSetting(ctx); pd != "" && preview.Domain != "" && preview.Domain != choice.Host {
		if left := rt.removePreviewDNS(ctx, *preview); len(left) > 0 {
			rt.logger.Warn("api: preview domain: old host records left behind", slog.String("domain", preview.Domain))
		}
	}

	rt.notifyPreviewPending(ctx, appName, gs, ev.HeadSHA, previewStatusDeployingText)
	rt.upsertPreviewComment(ctx, gs, preview, previewCommentBuilding, "")

	token, scope, err := rt.deployCredentialAt(ctx, appName, gs.RepoURL)
	if err != nil {
		rt.logger.Error("api: pull request webhook: resolve deploy token failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		rt.finishPreviewFailed(ctx, gs, preview, "resolve deploy token: "+err.Error())
		return http.StatusInternalServerError, "deploy failed\n"
	}

	sourceDir, cleanup, err := rt.gitSourceFetch(withCommitSigningApp(sourcecache.WithScope(ctx, scope), appName), gs.RepoURL, ev.HeadSHA, token)
	if err != nil {
		rt.logger.Error("api: pull request webhook: fetch source failed", slog.String("error", err.Error()), slog.String("app_name", appName), slog.Int("pr_number", ev.Number))
		rt.finishPreviewFailed(ctx, gs, preview, "fetch source: "+err.Error())
		return http.StatusInternalServerError, "deploy failed\n"
	}
	defer cleanup()

	wantDomain := choice.Host
	policy := rt.withPreviewSizeProfile(ctx, rt.previewSettings(ctx, appName))
	if forkSecretsApproved(ctx) {
		policy.AllowForkSecrets = true
	}
	policy, forkNotes := forkSafePreviewPolicy(ev.IsFork(), policy)
	vars := previewEnvVars{PRNumber: ev.Number, Branch: ev.HeadRef, HeadSHA: ev.HeadSHA, Fork: ev.IsFork(), Policy: policy, Siblings: rt.siblingPreviewURLs(ctx, appName, gs, ev)}
	current := *preview
	vars.StillCurrent = func(ctx context.Context) error { return rt.previewStillCurrent(ctx, current) }
	var held []store.DesiredService
	if vars.Fork {
		err := rt.secureForkPreview(ctx, current)
		if err == nil && !previewInheritsEnv(true, policy) {
			err = rt.untagForkPreview(ctx, current)
		}
		if err == nil {
			held, err = rt.unsecuredForkServices(ctx, current)
		}
		if err != nil {
			rt.logger.Error("api: pull request webhook: secure fork preview failed", slog.String("error", err.Error()), slog.String("app_name", appName), slog.Int("pr_number", ev.Number))
			rt.finishPreviewFailed(ctx, gs, preview, "what an earlier deploy of this fork preview could reach was not fully removed, so nothing was deployed")
			return http.StatusInternalServerError, "deploy failed\n"
		}
	}

	var (
		usedDomain     string
		domainConflict bool
		deployErr      error
	)
	static := isStaticPreviewSource(gs)
	migrateService := previewName
	runDeploy := func(domain string) (string, bool, error) {
		if !static {
			if err := rt.preGatePreviewContainer(ctx, appName, previewName, domain, policy); err != nil {
				return "", false, err
			}
		}
		switch {
		case gs.ComposePath != "":
			used, public, err := rt.deployPreviewCompose(ctx, appName, previewName, gs, sourceDir, domain, vars)
			migrateService = public
			return used, false, err
		case len(gs.Services) > 0:
			return rt.deployPreviewMulti(ctx, appName, previewName, gs, sourceDir, ev.HeadSHA, domain, vars)
		case static:
			return rt.deployPreviewStatic(ctx, appName, previewName, gs, sourceDir, ev.HeadSHA, domain, policy)
		default:
			return rt.deployPreviewSingle(ctx, appName, previewName, gs, sourceDir, ev.HeadSHA, domain, vars)
		}
	}
	usedDomain, domainConflict, deployErr = runDeploy(wantDomain)
	// A concurrent open for another PR can win the same label: pick again once, the winner now owns it.
	if deployErr == nil && domainConflict && rt.previewDomainSetting(ctx) != "" {
		if h, herr := rt.previewHostFor(ctx, appName, ev.Number, ev.HeadRef); herr == nil && h != "" && h != wantDomain {
			wantDomain = h
			usedDomain, domainConflict, deployErr = runDeploy(wantDomain)
		}
	}
	// A build can fail because its preview was closed or replaced: that is not this commit's failure.
	if deployErr != nil && !errors.Is(deployErr, errPreviewSuperseded) {
		if serr := rt.previewStillCurrent(ctx, current); errors.Is(serr, errPreviewSuperseded) {
			rt.logger.Warn("api: pull request webhook: superseded deploy failed", slog.String("error", deployErr.Error()), slog.String("app_name", appName), slog.Int("pr_number", ev.Number))
			deployErr = serr
		}
	}
	if errors.Is(deployErr, errPreviewSuperseded) {
		// The row belongs to whoever changed it, so no failure is written over it.
		rt.reportSupersededPreview(ctx, gs, current)
		return http.StatusOK, "ignored: " + deployErr.Error() + "\n"
	}
	// Also after a failed deploy: it can have replaced some of the services.
	if err := rt.startSecuredForkServices(ctx, held); err != nil && deployErr == nil {
		deployErr = err
	}
	if deployErr != nil {
		rt.logger.Error("api: pull request webhook: deploy failed", slog.String("error", deployErr.Error()), slog.String("app_name", appName), slog.Int("pr_number", ev.Number))
		rt.finishPreviewFailed(ctx, gs, preview, deployErr.Error())
		return http.StatusInternalServerError, "deploy failed\n"
	}

	var seedNotes []string
	if len(gs.Databases) > 0 && !static {
		var provisioned []store.PreviewEphemeralDatabase
		databases := forkSafeDatabases(vars.Fork, gs.Databases)
		provisioned, seedNotes = rt.provisionEphemeralDatabases(ctx, appName, preview.ID, previewName, databases)
		if len(gs.Services) == 0 && len(provisioned) == 1 {
			rt.attachEphemeralDatabase(ctx, previewName, provisioned[0])
		}
		rt.provisionDatabaseIsolations(ctx, preview.ID, previewName, databases)
	}

	// The environment's variables reach every service tagged with it, so a fork without the app's env gets no tag.
	inheritsEnv := previewInheritsEnv(vars.Fork, vars.Policy)
	if !inheritsEnv {
		preview.EnvironmentID = ""
	}
	// A static preview has no service row to tag with an environment.
	if !static && inheritsEnv {
		if _, environmentID, envErr := rt.ensurePreviewEnvironmentTier(ctx, appName); envErr != nil {
			rt.logger.Error("api: pull request webhook: ensure preview environment tier failed", slog.String("error", envErr.Error()), slog.String("app_name", appName))
		} else if tagErr := rt.tagPreviewWithEnvironment(ctx, previewName, gs, environmentID); tagErr != nil {
			rt.logger.Error("api: pull request webhook: tag preview environment failed", slog.String("error", tagErr.Error()), slog.String("app_name", appName), slog.Int("pr_number", ev.Number))
		} else {
			preview.EnvironmentID = environmentID
		}
	}

	if cur, getErr := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, appName, ev.Number); getErr == nil && cur.Status == store.PreviewStatusAwaitingApproval {
		rt.teardownPreviewApp(ctx, previewName)
		rt.teardownPreviewStatic(ctx, previewName)
		rt.teardownPreviewEphemeralDatabases(ctx, preview.ID)
		rt.teardownPreviewDatabaseIsolations(ctx, preview.ID)
		rt.reportSupersededPreview(ctx, gs, current)
		return http.StatusOK, "ignored: a newer fork push revoked this approval\n"
	}

	var notes []string
	if static {
		var exposeErr error
		notes, exposeErr = rt.finishStaticPreviewExposure(ctx, appName, previewName, usedDomain, policy)
		if exposeErr != nil {
			rt.logger.Error("api: pull request webhook: static preview exposure failed", slog.String("error", exposeErr.Error()), slog.String("app_name", appName), slog.Int("pr_number", ev.Number))
			reason := "preview not published: " + exposeErr.Error()
			if left := rt.closePreviewExposure(ctx, appName, previewName, usedDomain, func() []string { return rt.teardownPreviewStatic(ctx, previewName) }); len(left) > 0 {
				preview.Domain, reason = usedDomain, cleanupPendingReason(reason, left)
			}
			rt.finishPreviewFailed(ctx, gs, preview, reason)
			return http.StatusInternalServerError, "deploy failed\n"
		}
	} else {
		var gateErr error
		notes, gateErr = rt.finishPreviewExposure(ctx, appName, previewName, usedDomain, policy)
		if gateErr != nil {
			reason := "preview not published: " + gateErr.Error()
			if left := rt.closePreviewExposure(ctx, appName, previewName, usedDomain, func() []string { return rt.teardownPreviewApp(ctx, previewName) }); len(left) > 0 {
				preview.Domain, reason = usedDomain, cleanupPendingReason(reason, left)
			}
			rt.finishPreviewFailed(ctx, gs, preview, reason)
			return http.StatusInternalServerError, "preview gate failed\n"
		}
		notes = append(notes, seedNotes...)
		strategyNotes, createdDB, migrateErr := rt.applyPreviewDatabaseStrategyReady(ctx, preview, appName, previewName, gs, policy, policy.MigrateCommand != "")
		notes = append(notes, strategyNotes...)
		if vars.Fork {
			rt.markForkDatabases(ctx, preview.ID)
		}
		var migrateNote string
		if migrateErr == nil {
			migratePolicy := policy
			if gs.ComposePath != "" {
				// A stack brings its own database, so the app's database strategy does not apply.
				migratePolicy.DatabaseStrategy = store.PreviewDatabaseStrategyNone
			}
			if migrateErr = rt.checkPreviewMigrateEnv(ctx, appName, migrateService, gs, vars); migrateErr == nil {
				migrateNote, migrateErr = rt.runPreviewMigrate(ctx, migrateService, migratePolicy, len(gs.Databases) > 0)
			}
		}
		if migrateErr != nil {
			// Fail closed, but only a database this run created goes: an earlier push's seeded one stays.
			if createdDB {
				rt.teardownPreviewEphemeralDatabases(ctx, preview.ID)
				if clearErr := rt.apps.UpdateServiceDatabaseAttachment(ctx, previewName, nil); clearErr != nil {
					rt.logger.Error("api: clear preview database attachment failed", slog.String("error", clearErr.Error()), slog.String("preview_app", previewName))
				}
			}
			rt.logger.Error("api: pull request webhook: preview migrate failed", slog.String("error", migrateErr.Error()), slog.String("app_name", appName), slog.Int("pr_number", ev.Number))
			rt.finishPreviewFailed(ctx, gs, preview, migrateErr.Error())
			return http.StatusInternalServerError, "preview migration failed\n"
		}
		if migrateNote != "" {
			notes = append(notes, migrateNote)
		}
		// Last, so a worker never starts before the database is attached and migrated.
		notes = append(notes, rt.startPreviewWorkers(ctx, preview, appName, previewName, gs, vars)...)
	}

	preview.Status, preview.Domain, preview.StatusReason = store.PreviewStatusActive, usedDomain, strings.Join(append(notes, forkNotes...), "; ")
	statusCode := http.StatusOK
	if domainConflict {
		preview.StatusReason = fmt.Sprintf("domain %q was already in use, preview deployed without a domain", wantDomain)
		statusCode = http.StatusMultiStatus
	}
	// Applied last: the sweep finds a held back status by this prefix.
	running := rt.previewContainerRunning(ctx, previewName)
	if !running {
		preview.StatusReason = previewNotRunningReason(preview.StatusReason)
	}
	preview.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *preview); err != nil {
		rt.logger.Error("api: pull request webhook: finalize preview failed", slog.String("error", err.Error()), slog.String("app_name", appName), slog.Int("pr_number", ev.Number))
		rt.notifyPreviewFailure(ctx, appName, gs, ev.HeadSHA, previewStatusNotSavedText)
		return http.StatusInternalServerError, "internal error\n"
	}

	if running {
		rt.notifyPreviewSuccess(ctx, appName, gs, ev.HeadSHA, usedDomain)
	}
	rt.upsertPreviewCommentTimed(ctx, gs, preview, previewCommentReady, preview.StatusReason, time.Since(started))
	if !running {
		go rt.settlePreviewSoon(context.WithoutCancel(ctx), appName, ev.Number) //nolint:gosec // bounded, outlives the request on purpose
	}

	rt.logger.Info("api: pull request webhook: preview deployed", slog.String("app_name", appName), slog.Int("pr_number", ev.Number), slog.String("preview_app", previewName))
	return statusCode, fmt.Sprintf("preview deployed: %s\n", previewName)
}

// previewContainerRunning is false only when a runtime reports the preview
// container down. Status stays active (the orphan sweep fails stuck deploying
// rows), so the gap shows in the reason and the success notice waits.
func (rt *Router) previewContainerRunning(ctx context.Context, previewName string) bool {
	if rt.execRuntime == nil || rt.apps == nil {
		return true
	}
	svc, err := rt.apps.GetDesiredService(ctx, previewName)
	if err != nil || svc == nil {
		return true
	}
	_, running := rt.observedHostPort(ctx, svc)
	return running
}

const previewNotRunningMessage = "the preview container is not running yet"

func previewNotRunningReason(existing string) string {
	if existing == "" {
		return previewNotRunningMessage
	}
	return previewNotRunningMessage + "; " + existing
}

// currentPreviewReason drops the saved "not running yet" note once the container is up: the row is
// written at deploy time, before the container starts, and nothing rewrites it afterwards.
func (rt *Router) currentPreviewReason(ctx context.Context, p store.PreviewEnvironment) string {
	rest, noted := strings.CutPrefix(p.StatusReason, previewNotRunningMessage)
	if !noted || !rt.previewContainerRunning(ctx, p.PreviewAppID) {
		return p.StatusReason
	}
	return strings.TrimPrefix(rest, "; ")
}

// finishPreviewFailed marks preview Failed with reason, logged but not
// itself returned as an error: called only from paths that are already
// about to report a failure to the webhook caller. Also posts a failure
// commit status and updates the pull request's status comment, gs being the
// same connected git source every caller already has in scope.
func (rt *Router) finishPreviewFailed(ctx context.Context, gs store.GitSource, preview *store.PreviewEnvironment, reason string) {
	// A deploy that hit its time bound must still be recorded as failed.
	ctx = context.WithoutCancel(ctx)
	preview.Status, preview.StatusReason = store.PreviewStatusFailed, reason
	preview.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *preview); err != nil {
		rt.logger.Error("api: pull request webhook: mark preview failed failed", slog.String("error", err.Error()), slog.String("preview_id", preview.ID))
	}
	public := publicPreviewFailure(reason)
	rt.notifyPreviewFailure(ctx, preview.AppName, gs, preview.HeadSHA, public)
	rt.upsertPreviewComment(ctx, gs, preview, previewCommentFailed, public)
}

// previewEnvVars is what a preview deploy injects into every container it
// starts, so the app can know where it is running.
type previewEnvVars struct {
	PRNumber int
	Branch   string
	// HeadSHA is the pull request commit being deployed.
	HeadSHA string
	// Fork marks a pull request from another repository.
	Fork bool
	// Policy is the app's preview policy at deploy time.
	Policy store.PreviewAppSettings
	// StillCurrent is checked before each build and before the deploy; nil means nothing to check.
	StillCurrent func(ctx context.Context) error
	// NoSecrets keeps the app's secret, vault and shared values out of a preview of an uploaded folder or image.
	NoSecrets bool
	// Images are the images a compose preview runs, by service key: nothing is built.
	Images map[string]string
	// Siblings are the PREVIEW_URL_<APP> values of the group's other apps.
	Siblings map[string]string
}

// injectPreviewEnv sets PREVIEW_PR_NUMBER, PR_NUMBER and PREVIEW_BRANCH, plus
// PREVIEW_URL when domain is known, on a copy of env.
func injectPreviewEnv(env map[string]spec.EnvVar, vars previewEnvVars, previewURL string) map[string]spec.EnvVar {
	out := make(map[string]spec.EnvVar, len(env)+3)
	for k, v := range env {
		out[k] = v
	}
	if vars.PRNumber > 0 {
		out["PREVIEW_PR_NUMBER"] = spec.EnvVar{Value: strconv.Itoa(vars.PRNumber)}
		// Short alias for compose apps; an app that already defines PR_NUMBER keeps its own.
		if _, taken := out["PR_NUMBER"]; !taken {
			out["PR_NUMBER"] = spec.EnvVar{Value: strconv.Itoa(vars.PRNumber)}
		}
	}
	for k, v := range vars.Siblings {
		if _, taken := out[k]; !taken {
			out[k] = spec.EnvVar{Value: v}
		}
	}
	out["PREVIEW_BRANCH"] = spec.EnvVar{Value: vars.Branch}
	if previewURL != "" {
		out["PREVIEW_URL"] = spec.EnvVar{Value: previewURL}
	} else {
		delete(out, "PREVIEW_URL")
	}
	return out
}

// domainSlice returns nil for an empty domain, rather than a
// one-element slice holding "": spec.Service.Domains treats absence and
// an empty string differently downstream (store.DesiredService's own
// domain-uniqueness enforcement), so this keeps "no domain" genuinely
// absent instead of an empty-string domain no host could ever match.
func domainSlice(domain string) []string {
	if domain == "" {
		return nil
	}
	return []string{domain}
}

// applyPreviewEnvOverrides replaces svcSpec.Env, for every key present in
// overrides, with a plain literal value: a preview-specific override
// (PUT /api/v1/apps/{name}/preview-env/{key} on the parent app) always
// wins over whatever the parent's own Env/SecretEnv/VaultEnv held for
// that key, since the whole point is a preview-only value the parent
// itself never sees. Every other env var not named in overrides still
// inherits from the parent exactly as specServiceFromDesired already
// copied it.
func applyPreviewEnvOverrides(svcSpec *spec.Service, overrides map[string]string) {
	if len(overrides) == 0 {
		return
	}
	if svcSpec.Env == nil {
		svcSpec.Env = make(map[string]spec.EnvVar, len(overrides))
	}
	for k, v := range overrides {
		svcSpec.Env[k] = spec.EnvVar{Value: v}
	}
}

// deployPreviewSingle rebuilds appName's own production build config
// (specServiceFromDesired, the same reconstruction handleGitPushWebhook
// already uses) against the PR's checkout, under previewName. A domain
// collision (store.ErrDomainTaken) does not fail the deploy: it retries
// once with no domain at all, since a reachable preview under
// host:port is strictly more useful than no preview, and returns
// domainConflict=true so the caller can record why the preview has no
// domain instead of silently swallowing it.
func (rt *Router) deployPreviewSingle(ctx context.Context, appName, previewName string, gs store.GitSource, sourceDir, headSHA, wantDomain string, vars previewEnvVars) (usedDomain string, domainConflict bool, err error) {
	prod, err := rt.apps.GetDesiredService(ctx, appName)
	if err != nil {
		return "", false, fmt.Errorf("load production service %q: %w", appName, err)
	}

	gitBuild, err := gs.SpecBuild()
	if err != nil {
		return "", false, fmt.Errorf("resolve build settings for %q: %w", appName, err)
	}
	svcSpec := specServiceFromDesired(*prod, gitBuild)
	svcSpec.Static = gs.StaticOptions()
	if tag := previewImageTag(vars.Policy.ImageTagTemplate, vars.PRNumber, headSHA, vars.Branch); tag != "" {
		svcSpec.Build = spec.Build{Type: spec.BuildImage, Image: tag}
	}
	attachmentVar := ""
	if prod.DatabaseAttachment != nil {
		attachmentVar = prod.DatabaseAttachment.EnvVar
	}
	applyPreviewPolicy(&svcSpec, vars, attachmentVar)
	if previewInheritsEnv(vars.Fork, vars.Policy) {
		for _, k := range rt.previewEnvExcludes(ctx, appName) {
			delete(svcSpec.Env, k)
		}
		applyPreviewEnvOverrides(&svcSpec, prod.PreviewEnvOverrides)
		contexts, err := rt.loadContextConfigs(ctx, appName)
		if err != nil {
			return "", false, fmt.Errorf("load deploy contexts for %q: %w", appName, err)
		}
		unsized := svcSpec
		applyContextConfig(&svcSpec, deploycontext.For(vars.PRNumber, vars.Branch, productionBranch(gs)), vars.configBranch(), vars.usableContexts(contexts))
		reclampPreview(&svcSpec, vars.Policy)
		if err := rt.admitPreviewSizing(ctx, appName, []previewSizing{{previewName, unsized, svcSpec}}); err != nil {
			return "", false, err
		}
		branchOverrides, err := rt.apps.ListServiceBranchEnvOverrides(ctx, appName)
		if err != nil {
			return "", false, fmt.Errorf("load branch env overrides for %q: %w", appName, err)
		}
		if vars.NoSecrets {
			// The caller picks a folder preview's name, so a pattern must not hand it a branch's secret.
			branchOverrides = slices.DeleteFunc(branchOverrides, func(o store.ServiceBranchEnvOverride) bool { return o.Secret })
		}
		if err := applyBranchEnvOverrides(ctx, &svcSpec, appName, vars.configBranch(), branchOverrides, rt.secrets); err != nil {
			return "", false, fmt.Errorf("apply branch env overrides for %q: %w", appName, err)
		}
		if err := rt.applyPRPreviewEnv(ctx, &svcSpec, appName, vars.PRNumber); err != nil {
			return "", false, fmt.Errorf("apply pr env overrides for %q: %w", appName, err)
		}
		if vars.Fork {
			explicit, err := rt.explicitPreviewEnv(ctx, appName, prod.PreviewEnvOverrides, gs, vars)
			if err != nil {
				return "", false, err
			}
			if err := rt.checkForkPreviewEnv(ctx, appName, previewName, svcSpec, explicit); err != nil {
				return "", false, err
			}
		}
	}
	svcSpec.Domains = domainSlice(wantDomain)
	svcSpec.Env = injectPreviewEnv(svcSpec.Env, vars, rt.previewURLFor(ctx, wantDomain))
	if mail, err := rt.previewMailFor(ctx, appName, prod.ProjectID); err != nil {
		return "", false, err
	} else if mail != nil {
		svcSpec.Env = catchPreviewMailEnv(svcSpec.Env, mail.shared)
	}
	if vars.PRNumber > 0 {
		if svcSpec.Processes, err = rt.previewWorkerSpec(ctx, appName, gs, vars); err != nil {
			return "", false, fmt.Errorf("load worker processes of %q: %w", appName, err)
		}
	}
	req := deploy.Request{ServiceName: previewName, Service: svcSpec, Stored: prod, SourceDir: sourceDir, CommitSHA: headSHA, ImageRepo: previewName, Preview: true, CheckBaseImage: rt.previewImageCheck(previewName), ProjectID: prod.ProjectID}
	ctx = imagesig.WithProjectID(ctx, prod.ProjectID)

	before, err := rt.apps.GetDesiredService(ctx, previewName)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		return "", false, fmt.Errorf("load earlier copy %q: %w", previewName, err)
	}

	defer func() {
		if err != nil {
			rt.adoptFailedPreview(ctx, appName, previewName, previewInheritsEnv(vars.Fork, vars.Policy), previewName)
		}
	}()
	if before != nil {
		if err := rt.protectPreviewCopy(ctx, previewName, appName); err != nil {
			return "", false, err
		}
	}
	unprotected := map[string]error{}
	if before == nil {
		req.AfterSave = rt.protectSavedCopy(unprotected, func(name string) error {
			return rt.protectPreviewCopy(ctx, name, appName)
		})
	}
	deployCopy := func() error {
		_, derr := rt.builder.Deploy(ctx, req, build.SlogProgress(rt.logger))
		if perr := unprotected[previewName]; perr != nil {
			return rt.dropPreviewCopy(ctx, previewName, perr)
		}
		return derr
	}
	deployErr := deployCopy()
	usedDomain = wantDomain
	var domainTaken *store.ErrDomainTaken
	if deployErr != nil && wantDomain != "" && errors.As(deployErr, &domainTaken) {
		req.Service.Domains = nil
		req.Service.Env = injectPreviewEnv(req.Service.Env, vars, "")
		if retryErr := deployCopy(); retryErr != nil {
			return "", false, fmt.Errorf("deploy without domain after domain conflict: %w", retryErr)
		}
		usedDomain, domainConflict, deployErr = "", true, nil
	}
	if deployErr != nil {
		return "", false, deployErr
	}
	if err := rt.restartIfNewlyFiltered(ctx, previewName, before, svcSpec.Labels); err != nil {
		return "", false, fmt.Errorf("restart %q without shared database settings: %w", previewName, err)
	}

	if _, linkErr := rt.ensureAppLinked(ctx, previewName, previewName); linkErr != nil {
		return "", false, fmt.Errorf("link preview to app: %w", linkErr)
	}
	return usedDomain, domainConflict, nil
}

// protectPreviewCopy gives a saved preview copy the variable protection of the apps its values come from,
// the first one winning. A copy that was never saved needs none.
func (rt *Router) protectPreviewCopy(ctx context.Context, name string, from ...string) error {
	ctx = context.WithoutCancel(ctx)
	if _, err := rt.apps.GetDesiredService(ctx, name); errors.Is(err, store.ErrServiceNotFound) {
		return nil
	} else if err != nil {
		return fmt.Errorf("load preview copy %q: %w", name, err)
	}
	for _, app := range from {
		src, err := rt.carriedEnvSettings(ctx, app)
		if err != nil {
			return err
		}
		if err := rt.mergeEnvSettings(ctx, name, src); err != nil {
			return err
		}
	}
	return nil
}

// protectSavedCopy is the deploy hook that protects a copy as soon as its row exists. A copy it cannot
// protect is stopped and noted in failed: the caller drops it once the deploy's name locks are free.
func (rt *Router) protectSavedCopy(failed map[string]error, protect func(name string) error) func(context.Context, string) error {
	return func(ctx context.Context, name string) error {
		err := protect(name)
		if err == nil {
			return nil
		}
		failed[name] = err
		return errors.Join(err, rt.apps.UpdateServiceSuspended(context.WithoutCancel(ctx), name, true))
	}
}

// dropPreviewCopy removes a new copy that could not be protected and returns cause. It takes the name lock.
func (rt *Router) dropPreviewCopy(ctx context.Context, name string, cause error) error {
	teardownErr, err := rt.deleteApp(context.WithoutCancel(ctx), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		err = nil
	}
	return errors.Join(cause, teardownErr, err)
}

// adoptFailedPreview links the services a failed deploy still saved, so the teardown finds them, and
// tags them when tag is set. A service that was never saved is skipped.
func (rt *Router) adoptFailedPreview(ctx context.Context, appName, previewName string, tag bool, services ...string) {
	ctx = context.WithoutCancel(ctx)
	environmentID := ""
	if tag {
		_, id, envErr := rt.ensurePreviewEnvironmentTier(ctx, appName)
		if envErr != nil {
			rt.logger.Error("api: failed preview deploy: ensure environment tier failed", slog.String("error", envErr.Error()), slog.String("app_name", appName))
		} else {
			environmentID = id
		}
	}
	for _, name := range services {
		if _, err := rt.apps.GetDesiredService(ctx, name); errors.Is(err, store.ErrServiceNotFound) {
			continue
		} else if err != nil {
			rt.logger.Error("api: failed preview deploy: load service failed", slog.String("error", err.Error()), slog.String("service", name))
			continue
		}
		if _, err := rt.ensureAppLinked(ctx, previewName, name); err != nil {
			rt.logger.Error("api: failed preview deploy: link service failed", slog.String("error", err.Error()), slog.String("service", name))
		}
		if environmentID == "" {
			continue
		}
		if err := rt.environments.SetServiceEnvironment(ctx, name, environmentID); err != nil {
			rt.logger.Error("api: failed preview deploy: tag service failed", slog.String("error", err.Error()), slog.String("service", name))
		}
	}
}

// deployPreviewMulti fans out gs.Services (an app.yaml-style map) under
// previewName via the same deploy.Pipeline.DeploySpec fan-out a manual
// multi-service deploy uses. Only one service (previewPrimaryService's
// own pick) ever carries the preview domain, to avoid every fanned-out
// service claiming the same subdomain; the rest deploy with no domain,
// reachable only on the internal network the way a worker/db-adjacent
// service already is in production. Unlike the single-service path,
// this does not retry a domain-carrying service without its domain on a
// collision: DeploySpec's own per-service ServiceOutcome.Err already
// reports that service's failure independently of its siblings, which
// this treats as a domain-conflict-shaped partial success (the rest of
// the preview is still reachable) rather than special-casing the retry.
func (rt *Router) deployPreviewMulti(ctx context.Context, appName, previewName string, gs store.GitSource, sourceDir, headSHA, wantDomain string, vars previewEnvVars) (usedDomain string, domainConflict bool, err error) {
	services, primaryKey := previewServicesSpec(withoutExcludedServices(gs.Services, vars.Policy.ExcludeServices), wantDomain)
	var stored map[string]deploycontext.Config
	if previewInheritsEnv(vars.Fork, vars.Policy) {
		if stored, err = rt.loadContextConfigs(ctx, appName); err != nil {
			return "", false, fmt.Errorf("load deploy contexts for %q: %w", appName, err)
		}
	}
	mail, err := rt.previewMailFor(ctx, appName, rt.ownerProjectOfApp(ctx, appName))
	if err != nil {
		return "", false, err
	}
	// Applied after build.type compose expansion, which replaces a service and its env.
	var shape func(*spec.Service)
	if mail != nil {
		shape = func(s *spec.Service) { s.Env = catchPreviewMailEnv(s.Env, mail.shared) }
	}
	if vars.Fork {
		mailShape := shape
		shape = func(s *spec.Service) {
			if mailShape != nil {
				mailShape(s)
			}
			s.Labels = withLabel(s.Labels, forkSecuredLabel)
		}
	}
	var sized []previewSizing
	for k, svc := range services {
		domain := ""
		if len(svc.Domains) > 0 {
			domain = svc.Domains[0]
		}
		applyPreviewPolicy(&svc, vars, "")
		if previewInheritsEnv(vars.Fork, vars.Policy) {
			unsized := svc
			contextName := deploycontext.For(vars.PRNumber, vars.Branch, productionBranch(gs))
			contexts := vars.usableContexts(specContexts(svc.Contexts))
			applyContextConfig(&svc, contextName, vars.configBranch(), contexts)
			applyStoredSizing(&svc, contextName, vars.configBranch(), vars.usableContexts(stored))
			reclampPreview(&svc, vars.Policy)
			sized = append(sized, previewSizing{previewName + "-" + k, unsized, svc})
			if err := rt.applyPRPreviewEnv(ctx, &svc, appName, vars.PRNumber); err != nil {
				return "", false, fmt.Errorf("apply pr env overrides for %q: %w", appName, err)
			}
			if vars.Fork {
				var set spec.Service
				applyContextConfig(&set, contextName, vars.configBranch(), contexts)
				if err := rt.applyPRPreviewEnv(ctx, &set, appName, vars.PRNumber); err != nil {
					return "", false, fmt.Errorf("apply pr env overrides for %q: %w", appName, err)
				}
				if err := rt.checkForkPreviewEnv(ctx, appName, previewName+"-"+k, svc, set.Env); err != nil {
					return "", false, err
				}
			}
		}
		svc.Env = injectPreviewEnv(svc.Env, vars, rt.previewURLFor(ctx, domain))
		services[k] = svc
	}
	if err := rt.admitPreviewSizing(ctx, appName, sized); err != nil {
		return "", false, err
	}

	keys := make([]string, 0, len(services))
	for k := range services {
		keys = append(keys, k)
	}
	release, err := rt.lockAdmitPreviewServices(ctx, previewName, keys)
	if err != nil {
		return "", false, err
	}
	release = sync.OnceFunc(release)
	defer release()
	admittedNames := make(map[string]bool, len(keys))
	for _, k := range keys {
		admittedNames[previewName+"-"+k] = true
	}

	ctx, err = rt.previewSignatureScope(ctx, appName, appName+"-"+primaryKey)
	if err != nil {
		return "", false, fmt.Errorf("load signing policy for %q: %w", appName, err)
	}
	members, err := rt.appGroups.ListServicesByApp(ctx, previewName)
	if err != nil {
		return "", false, fmt.Errorf("load earlier copies of %q: %w", previewName, err)
	}
	before := make(map[string]*store.DesiredService, len(members))
	for i := range members {
		before[members[i].Name] = &members[i]
	}
	protectCopy := func(name string) error {
		return rt.protectPreviewCopy(ctx, name, appName+strings.TrimPrefix(name, previewName), appName)
	}
	for name := range before {
		if err := protectCopy(name); err != nil {
			return "", false, err
		}
	}
	unprotected := map[string]error{}
	outcomes, err := rt.builder.DeploySpec(ctx, deploy.MultiRequest{
		PublicURL:    rt.publicURLFunc(ctx),
		ShapeService: shape,
		AfterSave: rt.protectSavedCopy(unprotected, func(name string) error {
			if before[name] != nil {
				return nil
			}
			return protectCopy(name)
		}),
		AppName: previewName, Services: services, SourceDir: sourceDir, CommitSHA: headSHA, ImageRepoBase: previewName, Preview: true, PreviewParent: appName, CheckBaseImage: rt.previewImageCheck(previewName), ProjectID: rt.ownerProjectOfApp(ctx, appName),
		// Read-only on purpose: locking here would break the sorted lock order. Sizing of expanded names is TC-192.
		CheckServices: func(cctx context.Context, names []string) error {
			sorted := append([]string(nil), names...)
			sort.Strings(sorted)
			members := map[string]bool{}
			if existing, lerr := rt.appGroups.ListServicesByApp(cctx, previewName); lerr == nil {
				for _, m := range existing {
					members[m.Name] = true
				}
			}
			for _, n := range sorted {
				if admittedNames[n] {
					continue
				}
				if members[n] {
					continue
				}
				if ferr := rt.appNameCheck(withPreviewSystem(cctx), n); ferr != nil {
					return fmt.Errorf("preview service name %q: %w", n, ferr)
				}
				if herr := rt.clearStaleDeployHistory(cctx, n); herr != nil {
					return herr
				}
			}
			return nil
		},
	}, nil)
	defer func() {
		if err != nil {
			rt.adoptFailedPreview(ctx, appName, previewName, previewInheritsEnv(vars.Fork, vars.Policy), slices.Sorted(maps.Keys(admittedNames))...)
		}
	}()
	if len(unprotected) > 0 {
		// The delete takes the same name locks.
		release()
		errs := []error{err}
		for _, name := range slices.Sorted(maps.Keys(unprotected)) {
			errs = append(errs, rt.dropPreviewCopy(ctx, name, unprotected[name]))
		}
		return "", false, errors.Join(errs...)
	}
	if err != nil {
		return "", false, err
	}

	var failed []string
	primaryFailed := false
	var missingImage error
	for _, o := range outcomes {
		if o.Err == nil {
			// A failed service keeps its old labels, so its restart is due on the deploy that succeeds.
			if old := before[o.ServiceName]; old != nil {
				// The saved labels, since a compose file can add services the request does not name.
				saved, err := rt.apps.GetDesiredService(ctx, o.ServiceName)
				if err != nil {
					return "", false, fmt.Errorf("load preview service %q: %w", o.ServiceName, err)
				}
				if err := rt.restartIfNewlyFiltered(ctx, o.ServiceName, old, saved.Labels); err != nil {
					return "", false, fmt.Errorf("restart %q without shared database settings: %w", o.ServiceName, err)
				}
			}
			continue
		}
		failed = append(failed, o.ServiceKey)
		if errors.Is(o.Err, docker.ErrImageNotFound) {
			missingImage = docker.ErrImageNotFound
		}
		if o.ServiceKey == primaryKey {
			primaryFailed = true
		}
	}
	if len(failed) == len(outcomes) {
		err := fmt.Errorf("every service in the preview fan-out failed: %s", strings.Join(failed, ", "))
		if missingImage != nil {
			// Only the sentinel is kept, so registry text never reaches the message.
			err = fmt.Errorf("%w: %w", err, missingImage)
		}
		return "", false, err
	}
	if len(failed) == 0 {
		return wantDomain, false, nil
	}
	if primaryKey == "" || primaryFailed {
		return "", true, nil
	}
	return wantDomain, true, nil
}

// previewServicesSpec deep-copies services for a preview deploy: every
// entry's own production Domains are cleared (a preview must never
// silently claim a production domain), and domain, if non-empty, is
// assigned to exactly one service, the first (sorted, for determinism)
// key that had a domain of its own in production. Returns "" for
// primaryKey when no service had a production domain, or domain itself
// is empty: neither case has anything meaningful to assign.
func previewServicesSpec(services map[string]spec.Service, domain string) (map[string]spec.Service, string) {
	keys := make([]string, 0, len(services))
	for k := range services {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make(map[string]spec.Service, len(services))
	primaryKey := ""
	for _, k := range keys {
		svc := services[k]
		// Previews never inherit extra container privileges, matching the single service path.
		svc.Runtime = nil
		hadDomain := len(svc.Domains) > 0
		svc.Domains = nil
		if hadDomain && primaryKey == "" && domain != "" {
			svc.Domains = []string{domain}
			primaryKey = k
		}
		out[k] = svc
	}
	return out, primaryKey
}

// previewDomain is the host a preview requests, "" when no base or primary
// domain is configured (reachable by host:port only).
func (rt *Router) previewDomain(ctx context.Context, appName string, prNumber int) string {
	return rt.previewHost(ctx, appName, prNumber)
}

func (rt *Router) previewDomainForBranch(ctx context.Context, appName string, prNumber int, branch string) (string, error) {
	return rt.previewHostFor(ctx, appName, prNumber, branch)
}

// ensurePreviewEnvironmentTier returns appName's dedicated preview
// project/environment pair, creating either or both if this is the
// first preview ever deployed for appName. Deterministic IDs
// ("preview-<appName>"/"preview-env-<appName>"), not randomly minted
// ones: every app has at most one preview project/environment pair by
// construction, so a lookup never needs a separate index, and creating
// it is naturally idempotent (GetProject/GetEnvironment already tell us
// whether it exists).
//
// One dedicated Environment per app, not one per PR: an Environment's
// only real behavior in this codebase is its shared env-var tier
// (SetEnvironmentEnvVars), which is inherently a per-tier concern (a
// shared preview database URL, a shared feature-flag key), not a
// per-instance one; a PR's own identity (branch, SHA, PR number)
// already lives on its own preview_environments row and its own preview
// service name, so a dedicated Environment per PR would only add N
// throwaway rows an operator would never have a reason to configure
// individually.
func (rt *Router) ensurePreviewEnvironmentTier(ctx context.Context, appName string) (projectID, environmentID string, err error) {
	projectID = "preview-" + appName
	if _, getErr := rt.projects.GetProject(ctx, projectID); errors.Is(getErr, store.ErrProjectNotFound) {
		if saveErr := rt.projects.SaveProject(ctx, store.Project{ID: projectID, Name: appName + " previews", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}); saveErr != nil {
			return "", "", fmt.Errorf("ensure preview project: %w", saveErr)
		}
	} else if getErr != nil {
		return "", "", fmt.Errorf("load preview project: %w", getErr)
	}

	environmentID = previewTierEnvironmentID(appName)
	if _, getErr := rt.environments.GetEnvironment(ctx, environmentID); errors.Is(getErr, store.ErrEnvironmentNotFound) {
		if saveErr := rt.environments.SaveEnvironment(ctx, store.Environment{ID: environmentID, ProjectID: projectID, Name: "Preview", Kind: store.EnvironmentKindPreview, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}); saveErr != nil {
			return "", "", fmt.Errorf("ensure preview environment: %w", saveErr)
		}
	} else if getErr != nil {
		return "", "", fmt.Errorf("load preview environment: %w", getErr)
	}
	return projectID, environmentID, nil
}

// previewTierEnvironmentID is the environment every preview of appName is tagged with.
func previewTierEnvironmentID(appName string) string { return "preview-env-" + appName }

// tagPreviewWithEnvironment tags every service a preview deployed
// (previewName itself for a single-service preview, or every sibling
// under previewName's own store.App for a fan-out one) with
// environmentID.
func (rt *Router) tagPreviewWithEnvironment(ctx context.Context, previewName string, gs store.GitSource, environmentID string) error {
	if len(gs.Services) == 0 && gs.ComposePath == "" {
		return rt.environments.SetServiceEnvironment(ctx, previewName, environmentID)
	}

	app, err := rt.appGroups.GetAppByName(ctx, previewName)
	if err != nil {
		return fmt.Errorf("load preview app: %w", err)
	}
	services, err := rt.appGroups.ListServicesByApp(ctx, app.ID)
	if err != nil {
		return fmt.Errorf("list preview services: %w", err)
	}
	// The mail catcher takes no environment variables.
	for _, svc := range withoutPreviewMail(services) {
		if err := rt.environments.SetServiceEnvironment(ctx, svc.Name, environmentID); err != nil {
			return fmt.Errorf("tag %q: %w", svc.Name, err)
		}
	}
	return nil
}
