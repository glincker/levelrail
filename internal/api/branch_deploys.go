package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/branchdeploy"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

const (
	envBranchDeployTTL        = "APP_BRANCH_DEPLOY_TTL"
	envBranchDeployMaxPerApp  = "APP_BRANCH_DEPLOY_MAX_PER_APP"
	defaultBranchDeployTTL    = 14 * 24 * time.Hour
	defaultBranchDeployMaxApp = 10
	branchRefPrefix           = "refs/heads/"
	branchMessageMax          = 200
)

// BranchDeployStore is the store surface branch deploys need. *store.DB satisfies it.
type BranchDeployStore interface {
	GetBranchDeploySettings(ctx context.Context, appName string) (store.BranchDeploySettings, error)
	SaveBranchDeploySettings(ctx context.Context, s store.BranchDeploySettings) error
	SaveBranchDeploy(ctx context.Context, b store.BranchDeploy) error
	UpdateBranchDeploy(ctx context.Context, b store.BranchDeploy) error
	GetBranchDeployBySlug(ctx context.Context, appName, slug string) (*store.BranchDeploy, error)
	ListBranchDeploysByApp(ctx context.Context, appName string) ([]store.BranchDeploy, error)
	ListBranchDeploys(ctx context.Context) ([]store.BranchDeploy, error)
	BranchDeployAppExists(ctx context.Context, deployAppID string) (bool, error)
	DeleteBranchDeploy(ctx context.Context, id string) error
	MarkBranchDeploysRemoving(ctx context.Context, appName string) error
	CreateBranchDeployDatabase(ctx context.Context, p store.PreviewEphemeralDatabase) (store.PreviewEphemeralDatabase, error)
}

// branchDeployTTL is how long a branch deploy may go without a push before the sweep removes it.
func branchDeployTTL() time.Duration {
	if d, err := time.ParseDuration(os.Getenv(envBranchDeployTTL)); err == nil && d > 0 {
		return d
	}
	return defaultBranchDeployTTL
}

func branchDeployMaxPerApp() int {
	if n, err := strconv.Atoi(os.Getenv(envBranchDeployMaxPerApp)); err == nil && n > 0 {
		return n
	}
	return defaultBranchDeployMaxApp
}

func branchSlug(appName, branch string) string {
	return branchdeploy.Slug(branch, branchdeploy.MaxSlugLen(appName))
}

// branchDeployHost is the stable hostname for a branch: one label under the
// apps base domain so its wildcard record covers it, else br-<slug>.<app>.<primary>.
func (rt *Router) branchDeployHost(ctx context.Context, appName, slug string) (string, error) {
	if h, ok, err := rt.branchDomainHost(ctx, appName, slug, branchdeploy.AppName(appName, slug)); err != nil {
		return "", err
	} else if ok {
		return h, nil
	}
	if base := rt.appsBaseDomain(ctx); base != "" {
		return appBaseHost(branchdeploy.AppName(appName, slug), base), nil
	}
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil || settings.PrimaryDomain == "" {
		return "", nil
	}
	return fmt.Sprintf("br-%s.%s.%s", slug, ingress.SanitizeDNSLabel(appName), settings.PrimaryDomain), nil
}

func branchDeployScope(slug string) string { return forgeEnvPreview + ":branch:" + slug }

func productionBranch(gs store.GitSource) string {
	if gs.Branch == "" {
		return webhook.DefaultBranch
	}
	return gs.Branch
}

// handleBranchDeployPush routes a push to branch deploy handling. handled is
// false when the push is not a branch deploy matter and normal handling applies.
func (rt *Router) handleBranchDeployPush(ctx context.Context, appName string, gs store.GitSource, ev webhook.PushEvent) (status int, message string, handled bool) {
	if rt.branchDeploys == nil || !strings.HasPrefix(ev.Ref, branchRefPrefix) {
		return 0, "", false
	}
	branch := strings.TrimPrefix(ev.Ref, branchRefPrefix)
	if isLocalPreviewBranch(branch) {
		return http.StatusOK, "ignored: not a branch name\n", true
	}
	if ev.Deleted {
		status, message = rt.teardownBranchDeployForDelete(ctx, appName, gs, branch)
		return status, message, true
	}
	if effectiveGitSourceTriggerMode(gs.TriggerMode) != spec.TriggerModePush {
		return 0, "", false
	}
	cfg, err := rt.branchDeploys.GetBranchDeploySettings(ctx, appName)
	if err != nil {
		rt.logger.Error("api: branch deploy: load settings failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		return http.StatusInternalServerError, "internal error\n", true
	}
	if !(branchdeploy.Settings{Mode: cfg.Mode, Patterns: cfg.Patterns}).Eligible(branch, productionBranch(gs)) {
		return 0, "", false
	}
	if msg := skipPushForMarker(ev.HeadMessage); msg != "" && !isWebhookReplay(ctx) {
		return http.StatusOK, msg, true
	}
	if rt.builder == nil {
		return http.StatusNotImplemented, "git push deploys are not configured on this control plane\n", true
	}
	status, message = rt.deployBranch(ctx, appName, gs, branch, ev)
	return status, message, true
}

// The delivery note keeps the branch, so Status can tell when the tracked branch has changed since.
func productionBranchDeletedMessage(branch string) string {
	return fmt.Sprintf("ignored: the production branch was deleted, nothing was changed (tracked branch %q)\n", branch)
}

func (rt *Router) teardownBranchDeployForDelete(ctx context.Context, appName string, gs store.GitSource, branch string) (int, string) {
	if branch == productionBranch(gs) {
		return http.StatusOK, productionBranchDeletedMessage(branch)
	}
	slug := branchSlug(appName, branch)
	row, err := rt.branchDeploys.GetBranchDeployBySlug(ctx, appName, slug)
	if errors.Is(err, store.ErrBranchDeployNotFound) {
		return http.StatusOK, fmt.Sprintf("ignored: no branch deploy for deleted branch %q\n", branch)
	}
	if err != nil {
		rt.logger.Error("api: branch deploy: load for delete failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		return http.StatusInternalServerError, "internal error\n"
	}
	if isLocalPreviewBranch(row.Branch) {
		return http.StatusOK, fmt.Sprintf("ignored: no branch deploy for deleted branch %q\n", branch)
	}
	status, msg := rt.teardownBranchDeploy(ctx, *row)
	if status < http.StatusBadRequest {
		rt.deactivateForgeDeployments(ctx, appName, gs, branchDeployScope(slug))
	}
	return status, msg
}

const (
	envDeployCoalesceWindow     = "APP_DEPLOY_COALESCE_WINDOW"
	defaultDeployCoalesceWindow = 15 * time.Second
)

// branchDeployCoalesced reports whether row is already deploying sha and started inside window, so a repeat trigger adds nothing.
func branchDeployCoalesced(row *store.BranchDeploy, sha string, now time.Time, window time.Duration) bool {
	if row.Status != store.BranchDeployDeploying || sha == "" || row.HeadSHA != sha {
		return false
	}
	started, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	return err == nil && now.Sub(started) < window
}

// beginBranchDeploy creates or reuses the row for branch and marks it deploying.
func (rt *Router) beginBranchDeploy(ctx context.Context, appName, branch, slug string, ev webhook.PushEvent) (*store.BranchDeploy, int, string) {
	rt.branchDeployMu.Lock()
	defer rt.branchDeployMu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	row, err := rt.branchDeploys.GetBranchDeployBySlug(ctx, appName, slug)
	switch {
	case err == nil:
		// The slug is shared, so neither kind may take over the other's app and database.
		if isLocalPreviewBranch(row.Branch) != isLocalPreviewBranch(branch) {
			return nil, http.StatusConflict, fmt.Sprintf("refused: %q is already used by another preview of this app\n", slug)
		}
		window := rt.tunableDuration(ctx, runtimesettings.KeyDeployCoalesceWindow, envDeployCoalesceWindow, defaultDeployCoalesceWindow)
		if branchDeployCoalesced(row, ev.After, time.Now().UTC(), window) {
			return nil, http.StatusOK, fmt.Sprintf("ignored: %q is already deploying this commit\n", branch)
		}
		// In use again: a failed teardown left on a database would let the sweep delete its data.
		if cerr := rt.clearBranchTeardowns(ctx, row.ID); cerr != nil {
			rt.logger.Error("api: branch deploy: reset database teardown failed", slog.String("error", cerr.Error()), slog.String("app_name", appName))
			return nil, http.StatusInternalServerError, "internal error\n"
		}
		row.Branch, row.HeadSHA, row.HeadMessage = branch, ev.After, firstLine(ev.HeadMessage, branchMessageMax)
		row.Status, row.StatusReason, row.UpdatedAt = store.BranchDeployDeploying, "", now
		if uerr := rt.branchDeploys.UpdateBranchDeploy(ctx, *row); uerr != nil {
			rt.logger.Error("api: branch deploy: update row failed", slog.String("error", uerr.Error()), slog.String("app_name", appName))
			return nil, http.StatusInternalServerError, "internal error\n"
		}
		return row, 0, ""
	case !errors.Is(err, store.ErrBranchDeployNotFound):
		rt.logger.Error("api: branch deploy: load row failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		return nil, http.StatusInternalServerError, "internal error\n"
	}

	existing, err := rt.branchDeploys.ListBranchDeploysByApp(ctx, appName)
	if err != nil {
		rt.logger.Error("api: branch deploy: list rows failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		return nil, http.StatusInternalServerError, "internal error\n"
	}
	if limit := branchDeployMaxPerApp(); len(existing) >= limit {
		return nil, http.StatusOK, fmt.Sprintf("ignored: %q already has %d branch deploys (limit %d, set %s)\n", appName, len(existing), limit, envBranchDeployMaxPerApp)
	}
	deployApp := branchdeploy.AppName(appName, slug)
	// A new branch deploy must not land on a compose stack's name and join its records.
	if taken, terr := rt.stackNameTaken(ctx, deployApp); terr != nil {
		rt.logger.Error("api: branch deploy: check app name failed", slog.String("error", terr.Error()), slog.String("deploy_app", deployApp))
		return nil, http.StatusInternalServerError, "internal error\n"
	} else if taken {
		return nil, http.StatusConflict, fmt.Sprintf("refused: branch app name %q is already an app\n", deployApp)
	}
	// A static deploy has no service row, so its name is taken by the site itself.
	if exists, serr := rt.staticSiteExists(ctx, deployApp); serr != nil {
		rt.logger.Error("api: branch deploy: check static site name failed", slog.String("error", serr.Error()), slog.String("deploy_app", deployApp))
		return nil, http.StatusInternalServerError, "internal error\n"
	} else if exists {
		return nil, http.StatusConflict, fmt.Sprintf("refused: %q is already a static site\n", deployApp)
	}
	if isLocalPreviewBranch(branch) {
		// The caller picks this name, so it must not reach an app that happens to have it.
		if _, gerr := rt.apps.GetDesiredService(ctx, deployApp); gerr == nil {
			return nil, http.StatusConflict, fmt.Sprintf("refused: %q is already an app\n", deployApp)
		} else if !errors.Is(gerr, store.ErrServiceNotFound) {
			rt.logger.Error("api: branch deploy: check service name failed", slog.String("error", gerr.Error()), slog.String("deploy_app", deployApp))
			return nil, http.StatusInternalServerError, "internal error\n"
		}
	}
	id, err := store.NewBranchDeployID()
	if err != nil {
		rt.logger.Error("api: branch deploy: mint id failed", slog.String("error", err.Error()))
		return nil, http.StatusInternalServerError, "internal error\n"
	}
	row = &store.BranchDeploy{
		ID: id, AppName: appName, Branch: branch, Slug: slug, DeployAppID: deployApp,
		HeadSHA: ev.After, HeadMessage: firstLine(ev.HeadMessage, branchMessageMax), Status: store.BranchDeployDeploying, CreatedAt: now, UpdatedAt: now,
	}
	if err := rt.branchDeploys.SaveBranchDeploy(ctx, *row); err != nil {
		rt.logger.Error("api: branch deploy: save row failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		return nil, http.StatusInternalServerError, "internal error\n"
	}
	return row, 0, ""
}

func (rt *Router) failBranchDeploy(ctx context.Context, row *store.BranchDeploy, reason string) {
	row.Status, row.StatusReason = store.BranchDeployFailed, reason
	row.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.branchDeploys.UpdateBranchDeploy(ctx, *row); err != nil {
		rt.logger.Error("api: branch deploy: mark failed failed", slog.String("error", err.Error()), slog.String("branch_deploy_id", row.ID))
	}
}

// deployBranch builds the pushed commit under the branch's stable app name,
// reusing the preview deploy path so env, policy and exposure rules match.
func (rt *Router) deployBranch(ctx context.Context, appName string, gs store.GitSource, branch string, ev webhook.PushEvent) (int, string) {
	slug := branchSlug(appName, branch)
	wantDomain, hostErr := rt.branchDeployHost(ctx, appName, slug)
	dep := rt.beginForgeDeployment(ctx, appName, gs, ev.After, forgeEnvPreview, branchDeployScope(slug), rt.previewURLFor(ctx, wantDomain))
	status, message := rt.deployBranchInner(ctx, appName, gs, branch, slug, previewHostChoice{Host: wantDomain, Err: hostErr}, ev)
	dep.finish(ctx, deploymentStateFor(status, message), strings.TrimSpace(message))
	return status, message
}

func (rt *Router) deployBranchInner(ctx context.Context, appName string, gs store.GitSource, branch, slug string, choice previewHostChoice, ev webhook.PushEvent) (int, string) {
	asked := time.Now().UTC()
	if rt.branchDeployRunning(ctx, appName, slug, ev.After) {
		return http.StatusOK, fmt.Sprintf("ignored: %q is already deploying this commit\n", branch)
	}
	defer lockBranchDeploy(appName, slug)()
	if status, message := rt.settleBranchDeploy(ctx, appName, branch, slug, ev.After, asked); status != 0 {
		return status, message
	}
	row, status, message := rt.beginBranchDeploy(ctx, appName, branch, slug, ev)
	if row == nil {
		return status, message
	}
	return rt.runBranchDeploy(ctx, appName, gs, row, choice, func(ctx context.Context) (string, func(), error) {
		token, scope, err := rt.deployCredentialAt(ctx, appName, gs.RepoURL)
		if err != nil {
			return "", nil, fmt.Errorf("resolve deploy token: %w", err)
		}
		return rt.gitSourceFetch(withCommitSigningApp(sourcecache.WithScope(ctx, scope), appName), gs.RepoURL, row.HeadSHA, token)
	})
}

// branchSourceFetch puts the files of a branch deploy in a directory that cleanup removes.
type branchSourceFetch func(ctx context.Context) (dir string, cleanup func(), err error)

// runBranchDeploy builds and publishes row, which beginBranchDeploy marked deploying. The caller holds the branch lock.
func (rt *Router) runBranchDeploy(ctx context.Context, appName string, gs store.GitSource, row *store.BranchDeploy, choice previewHostChoice, fetch branchSourceFetch) (int, string) {
	branch, slug := row.Branch, row.Slug
	if choice.Err != nil {
		rt.failBranchDeploy(ctx, row, "no preview host could be assigned: "+choice.Err.Error())
		return http.StatusInternalServerError, "deploy failed\n"
	}
	wantDomain := choice.Host
	// A saved host outside the current preview domain is replaced, so its records go first.
	if rt.previewDomainSetting(ctx) != "" && row.Domain != "" && row.Domain != wantDomain {
		if left := rt.removePreviewDNS(ctx, store.PreviewEnvironment{AppName: row.AppName, PreviewAppID: row.DeployAppID, Domain: row.Domain}); len(left) > 0 {
			rt.logger.Warn("api: branch deploy: old host records left behind", slog.String("domain", row.Domain))
		}
	}
	sourceDir, cleanup, err := fetch(ctx)
	if err != nil {
		rt.logger.Error("api: branch deploy: fetch source failed", slog.String("error", err.Error()), slog.String("app_name", appName), slog.String("branch", branch))
		rt.failBranchDeploy(ctx, row, "fetch source: "+err.Error())
		return http.StatusInternalServerError, "deploy failed\n"
	}
	defer cleanup()

	policy := rt.withPreviewSizeProfile(ctx, rt.previewSettings(ctx, appName))
	dbPlan, err := rt.planBranchDatabases(ctx, row)
	if err != nil {
		// Fail closed: deploying blind could leave the branch on production's database settings.
		rt.logger.Error("api: branch deploy: plan database failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		rt.failBranchDeploy(ctx, row, "the branch database setting could not be read")
		return http.StatusInternalServerError, "deploy failed\n"
	}
	// Always the branch setting: the shared strategy opts pull request previews into production, never branches.
	policy.DatabaseStrategy = dbPlan.strategy
	if isLocalPreviewBranch(branch) {
		// The template names an image CI built, which has nothing to do with an uploaded folder.
		policy.ImageTagTemplate = ""
	}
	vars := previewEnvVars{Branch: branch, HeadSHA: row.HeadSHA, Policy: policy, NoSecrets: isLocalPreviewBranch(branch)}
	static := isStaticPreviewSource(gs)
	migrateService := ""
	var (
		usedDomain     string
		domainConflict bool
		deployErr      error
	)
	runDeploy := func(domain string) (string, bool, error) {
		if static {
			return rt.deployPreviewStatic(ctx, appName, row.DeployAppID, gs, sourceDir, row.HeadSHA, domain, policy)
		}
		if err := rt.preGatePreviewContainer(ctx, appName, row.DeployAppID, domain, policy); err != nil {
			return "", false, err
		}
		switch {
		case gs.ComposePath != "":
			used, public, err := rt.deployPreviewCompose(ctx, appName, row.DeployAppID, gs, sourceDir, domain, vars)
			migrateService = public
			return used, false, err
		case len(gs.Services) > 0:
			return rt.deployPreviewMulti(ctx, appName, row.DeployAppID, gs, sourceDir, row.HeadSHA, domain, vars)
		default:
			return rt.deployPreviewSingle(ctx, appName, row.DeployAppID, gs, sourceDir, row.HeadSHA, domain, vars)
		}
	}
	usedDomain, domainConflict, deployErr = runDeploy(wantDomain)
	// A concurrent deploy can win the same label: pick again once, the winner now owns it.
	if deployErr == nil && domainConflict && rt.previewDomainSetting(ctx) != "" {
		if h, herr := rt.branchDeployHost(ctx, appName, slug); herr == nil && h != "" && h != wantDomain {
			wantDomain = h
			usedDomain, domainConflict, deployErr = runDeploy(wantDomain)
		}
	}
	if deployErr != nil {
		rt.logger.Error("api: branch deploy: deploy failed", slog.String("error", deployErr.Error()), slog.String("app_name", appName), slog.String("branch", branch))
		rt.failBranchDeploy(ctx, row, deployErr.Error())
		return http.StatusInternalServerError, "deploy failed\n"
	}

	// A static site has no service row to tag.
	if !static {
		if _, envID, envErr := rt.ensurePreviewEnvironmentTier(ctx, appName); envErr != nil {
			rt.logger.Error("api: branch deploy: ensure environment tier failed", slog.String("error", envErr.Error()), slog.String("app_name", appName))
		} else if tagErr := rt.tagPreviewWithEnvironment(ctx, row.DeployAppID, gs, envID); tagErr != nil {
			rt.logger.Error("api: branch deploy: tag environment failed", slog.String("error", tagErr.Error()), slog.String("app_name", appName))
		}
	}

	expose, undo := rt.finishPreviewExposure, func() []string { return rt.teardownPreviewApp(ctx, row.DeployAppID) }
	if static {
		expose = rt.finishStaticPreviewExposure
		undo = func() []string { return rt.teardownOwnedPreviewSite(ctx, row.DeployAppID, row.DeployAppID) }
	}
	notes, gateErr := expose(ctx, appName, row.DeployAppID, usedDomain, policy)
	if gateErr != nil {
		reason := "branch deploy not published: " + gateErr.Error()
		if left := rt.closePreviewExposure(ctx, appName, row.DeployAppID, usedDomain, undo); len(left) > 0 {
			row.Domain, reason = usedDomain, cleanupPendingReason(reason, left)
		}
		rt.failBranchDeploy(ctx, row, reason)
		return http.StatusInternalServerError, "deploy gate failed\n"
	}
	var (
		dbNotes []string
		dbErr   error
	)
	switch {
	case static:
	case gs.ComposePath != "":
		dbNotes, dbErr = rt.migrateBranchCompose(ctx, migrateService, policy)
	default:
		dbNotes, dbErr = rt.applyBranchDatabases(ctx, row, gs, policy, dbPlan)
	}
	notes = append(notes, dbNotes...)
	if usedDomain == "" && wantDomain != "" && !domainConflict {
		notes = append(notes, "no URL: none of the app's services has a domain, add one to the service that serves the app")
	}
	if dbErr != nil {
		rt.logger.Error("api: branch deploy: database step failed", slog.String("error", dbErr.Error()), slog.String("app_name", appName), slog.String("branch", branch))
		row.Domain = usedDomain
		rt.failBranchDeploy(ctx, row, dbErr.Error())
		return http.StatusInternalServerError, "branch database step failed\n"
	}
	row.Status, row.Domain, row.StatusReason = store.BranchDeployActive, usedDomain, strings.Join(notes, "; ")
	statusCode := http.StatusOK
	if domainConflict {
		row.StatusReason = fmt.Sprintf("domain %q was already in use, deployed without a domain", wantDomain)
		statusCode = http.StatusMultiStatus
	}
	row.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.branchDeploys.UpdateBranchDeploy(ctx, *row); err != nil {
		rt.logger.Error("api: branch deploy: finalize failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		return http.StatusInternalServerError, "internal error\n"
	}
	rt.logger.Info("api: branch deploy ready", slog.String("app_name", appName), slog.String("branch", branch), slog.String("deploy_app", row.DeployAppID))
	return statusCode, fmt.Sprintf("branch deployed: %s\n", row.DeployAppID)
}

// migrateBranchCompose runs the app's preview migration in the stack's public service. The stack
// brings its own database, so the branch database setting does not apply.
func (rt *Router) migrateBranchCompose(ctx context.Context, service string, policy store.PreviewAppSettings) ([]string, error) {
	policy.DatabaseStrategy = store.PreviewDatabaseStrategyNone
	note, err := rt.runPreviewMigrate(ctx, service, policy, false)
	if err != nil || note == "" {
		return nil, err
	}
	return []string{note}, nil
}

func branchDeployLockKey(appName, slug string) string { return "branch-deploy/" + appName + "/" + slug }

// lockBranchDeploy serializes deploy, teardown and sweep of one branch, so none works on resources another is changing.
func lockBranchDeploy(appName, slug string) func() {
	return lockAppName(branchDeployLockKey(appName, slug))
}

// branchDeployRunning lets a repeated trigger answer at once instead of waiting for the branch lock.
func (rt *Router) branchDeployRunning(ctx context.Context, appName, slug, sha string) bool {
	row, err := rt.branchDeploys.GetBranchDeployBySlug(ctx, appName, slug)
	if err != nil {
		return false
	}
	window := rt.tunableDuration(ctx, runtimesettings.KeyDeployCoalesceWindow, envDeployCoalesceWindow, defaultDeployCoalesceWindow)
	return branchDeployCoalesced(row, sha, time.Now().UTC(), window)
}

// settleBranchDeploy handles what changed before this push got the branch lock. A zero status means go on.
func (rt *Router) settleBranchDeploy(ctx context.Context, appName, branch, slug, sha string, asked time.Time) (int, string) {
	row, err := rt.branchDeploys.GetBranchDeployBySlug(ctx, appName, slug)
	if err != nil {
		return 0, "" // beginBranchDeploy reports a store failure
	}
	if row.Status == store.BranchDeployRemoving {
		// Left by a deleted app of the same name: nothing of it may be reused.
		if status, _ := rt.teardownBranchDeployLocked(ctx, *row); status != http.StatusOK {
			return http.StatusConflict, fmt.Sprintf("refused: %q of a deleted app is still being removed, push again later\n", row.DeployAppID)
		}
		return 0, ""
	}
	done, perr := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if perr == nil && sha != "" && row.HeadSHA == sha && row.Status == store.BranchDeployActive && done.After(asked) {
		return http.StatusOK, fmt.Sprintf("ignored: %q was just deployed at this commit\n", branch)
	}
	return 0, ""
}

// teardownBranchDeploy waits for a running deploy of the branch, then removes what is there now.
func (rt *Router) teardownBranchDeploy(ctx context.Context, row store.BranchDeploy) (int, string) {
	defer lockBranchDeploy(row.AppName, row.Slug)()
	cur, err := rt.branchDeploys.GetBranchDeployBySlug(ctx, row.AppName, row.Slug)
	if errors.Is(err, store.ErrBranchDeployNotFound) {
		return http.StatusOK, fmt.Sprintf("branch deploy %q removed\n", row.DeployAppID)
	}
	if err != nil {
		rt.logger.Error("api: branch deploy teardown: reload failed", slog.String("error", err.Error()), slog.String("branch_deploy_id", row.ID))
		return http.StatusInternalServerError, "internal error\n"
	}
	return rt.teardownBranchDeployLocked(ctx, *cur)
}

// sweepBranchDeploy tears row down if it is still due once locked. A busy branch is in use and is left alone.
func (rt *Router) sweepBranchDeploy(ctx context.Context, row store.BranchDeploy) (status int, message string) {
	release, ok := tryLockAppName(branchDeployLockKey(row.AppName, row.Slug))
	if !ok {
		return 0, ""
	}
	defer release()
	cur, err := rt.branchDeploys.GetBranchDeployBySlug(ctx, row.AppName, row.Slug)
	if errors.Is(err, store.ErrBranchDeployNotFound) {
		return 0, ""
	}
	if err != nil {
		return http.StatusInternalServerError, err.Error()
	}
	if !rt.branchDeployDue(ctx, *cur, time.Now().UTC()) {
		return 0, ""
	}
	return rt.teardownBranchDeployLocked(ctx, *cur)
}

// branchDeployDue reports a branch deploy that is idle, half removed, or left behind by a deleted app.
func (rt *Router) branchDeployDue(ctx context.Context, b store.BranchDeploy, now time.Time) bool {
	if b.Status == store.BranchDeployRemoving {
		return true
	}
	updated, err := time.Parse(time.RFC3339Nano, b.UpdatedAt)
	if err == nil && now.After(updated.Add(branchDeployTTL())) {
		return true
	}
	return rt.branchTeardownPending(ctx, b) || rt.branchParentGone(ctx, b.AppName)
}

// branchParentGone is true only when both lookups say so; any other error keeps the branch deploy.
func (rt *Router) branchParentGone(ctx context.Context, appName string) bool {
	if _, err := rt.apps.GetDesiredService(ctx, appName); !errors.Is(err, store.ErrServiceNotFound) {
		return false
	}
	_, err := rt.appGroups.GetAppByName(ctx, appName)
	return errors.Is(err, store.ErrAppNotFound)
}

// markBranchDeploysRemoving runs while the deleted app's name is still locked, before anyone can create it again.
func (rt *Router) markBranchDeploysRemoving(ctx context.Context, appName string) {
	if rt.branchDeploys == nil {
		return
	}
	if err := rt.branchDeploys.MarkBranchDeploysRemoving(context.WithoutCancel(ctx), appName); err != nil {
		rt.logger.Error("api: delete app: mark branch deploys failed", slog.String("error", err.Error()), slog.String("name", appName))
	}
}

// teardownRemovedBranchDeploys removes a deleted app's branch deploys and their databases. What fails or is busy stays marked for the sweep.
func (rt *Router) teardownRemovedBranchDeploys(ctx context.Context, appName string) {
	if rt.branchDeploys == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	rows, err := rt.branchDeploys.ListBranchDeploysByApp(ctx, appName)
	if err != nil {
		rt.logger.Error("api: delete app: list branch deploys failed", slog.String("error", err.Error()), slog.String("name", appName))
		return
	}
	for _, row := range rows {
		if row.Status != store.BranchDeployRemoving {
			continue
		}
		if status, _ := rt.sweepBranchDeploy(ctx, row); status != http.StatusOK {
			rt.logger.Warn("api: delete app: branch deploy removal pending", slog.String("name", appName), slog.String("deploy_app", row.DeployAppID))
		}
	}
}

// teardownBranchDeployLocked removes the app, its own databases, DNS and row. A partial failure keeps
// the row, marked failed with what is left, so a retry or the sweep finds it.
func (rt *Router) teardownBranchDeployLocked(ctx context.Context, row store.BranchDeploy) (int, string) {
	failed := rt.removePreviewDNS(ctx, store.PreviewEnvironment{AppName: row.AppName, PreviewAppID: row.DeployAppID, Domain: row.Domain})
	failed = append(failed, rt.teardownPreviewApp(ctx, row.DeployAppID)...)
	failed = append(failed, rt.teardownOwnedPreviewSite(ctx, row.DeployAppID, row.DeployAppID)...)
	failed = append(failed, rt.teardownPreviewEphemeralDatabases(ctx, row.ID)...)
	if len(failed) > 0 {
		row.Status = store.BranchDeployFailed
		row.StatusReason = fmt.Sprintf("teardown left %d resource(s) undeleted: %s", len(failed), strings.Join(failed, ", "))
		row.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if err := rt.branchDeploys.UpdateBranchDeploy(ctx, row); err != nil {
			rt.logger.Error("api: branch deploy teardown: record failure failed", slog.String("error", err.Error()), slog.String("branch_deploy_id", row.ID))
		}
		return http.StatusMultiStatus, fmt.Sprintf("branch deploy teardown partially failed: %d resource(s) undeleted\n", len(failed))
	}
	if err := rt.branchDeploys.DeleteBranchDeploy(ctx, row.ID); err != nil && !errors.Is(err, store.ErrBranchDeployNotFound) {
		rt.logger.Error("api: branch deploy teardown: delete row failed", slog.String("error", err.Error()), slog.String("branch_deploy_id", row.ID))
		return http.StatusInternalServerError, "internal error\n"
	}
	rt.logger.Info("api: branch deploy removed", slog.String("app_name", row.AppName), slog.String("branch", row.Branch))
	return http.StatusOK, fmt.Sprintf("branch deploy %q removed\n", row.DeployAppID)
}

// SweepStaleBranchDeploys removes branch deploys with no push for the idle TTL.
// One failing teardown never blocks the rest; a partial teardown counts as
// handled because it bumps the row's update time.
func (rt *Router) SweepStaleBranchDeploys(ctx context.Context) (swept int, err error) {
	if rt.branchDeploys == nil {
		return 0, nil
	}
	all, listErr := rt.branchDeploys.ListBranchDeploys(ctx)
	if listErr != nil {
		return 0, fmt.Errorf("api: sweep branch deploys: list: %w", listErr)
	}
	var errs []error
	for _, b := range all {
		if !rt.branchDeployDue(ctx, b, time.Now().UTC()) {
			continue
		}
		status, message := rt.sweepBranchDeploy(ctx, b)
		if status == 0 {
			continue
		}
		if status >= http.StatusInternalServerError {
			errs = append(errs, fmt.Errorf("branch deploy %q (app %q): %s", b.ID, b.AppName, message))
			continue
		}
		swept++
	}
	return swept, errors.Join(errs...)
}
