package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/baseimage"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// appsWithBaseUpdate lists apps whose running build has a base image that moved,
// sorted, and whether any of them is a confirmed security fix.
func (rt *Router) appsWithBaseUpdate(ctx context.Context) (names []string, securityFix bool, err error) {
	// ref: da17a5ff6b55
	rows, err := rt.baseImages.List(ctx, "")
	if err != nil {
		return nil, false, fmt.Errorf("list base images: %w", err)
	}
	byApp := map[string][]store.BaseImage{}
	for _, row := range rows {
		byApp[row.App] = append(byApp[row.App], row)
	}
	for app, appRows := range byApp {
		svc, err := rt.apps.GetDesiredService(ctx, app)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return nil, false, fmt.Errorf("load app %s: %w", app, err)
		}
		report := baseimage.Describe(appRows, svc.Image)
		if report.UpdateAvailable {
			names = append(names, app)
			securityFix = securityFix || report.SecurityFix
		}
	}
	slices.Sort(names)
	return names, securityFix, nil
}

// deployableBaseUpdates is the no selector target list: apps the caller cannot
// deploy are left out, so their names are not disclosed.
func (rt *Router) deployableBaseUpdates(r *http.Request) ([]string, error) {
	names, _, err := rt.appsWithBaseUpdate(r.Context())
	if err != nil {
		return nil, err
	}
	p, err := rt.bulkPrincipal(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller: %w", err)
	}
	return slices.DeleteFunc(names, func(n string) bool { return !p.allowed(AbilityDeploy, n) }), nil
}

// bulkRebuildBase queues one app's rebuild under the same gates as the single
// route. Bulk has no freeze override, so a frozen app is skipped.
func (rt *Router) bulkRebuildBase(ctx context.Context, svc store.DesiredService, dryRun bool) (status, message string) {
	fail := func(what string, err error) (string, string) {
		rt.logger.Error("api: bulk apps: rebuild base image: "+what+" failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
		return bulkStatusError, what + " failed"
	}
	st, err := rt.baseImageState(ctx, svc.Name)
	if err != nil {
		return fail("base image lookup", err)
	}
	if st.reason != "" {
		return bulkStatusSkipped, baseRebuildMessages[st.reason]
	}
	if ps, ok := rt.apps.(appProtectionStore); ok {
		p, err := ps.GetAppProtection(ctx, svc.Name)
		if err != nil {
			return fail("protection check", err)
		}
		if p != nil {
			return bulkStatusSkipped, "app is protected: unprotect it first"
		}
	}
	if risky, err := rt.needsRiskyApproval(ctx, svc); err != nil {
		return fail("approval check", err)
	} else if risky {
		return bulkStatusSkipped, "needs deploy approval: deploy it individually to go through approval"
	}
	if rt.deploySafety != nil {
		freeze, err := deploy.CheckFreeze(ctx, rt.deploySafety, svc.Name, time.Now())
		if err != nil {
			return fail("freeze check", err)
		}
		if freeze.Frozen {
			return bulkStatusSkipped, (&deploy.FrozenError{Status: freeze}).Error()
		}
	}
	if reason := rt.nodeBlockReason(ctx, svc.NodeID); reason != "" {
		return bulkStatusSkipped, "this node is out of room (" + reason + ")"
	}
	if dryRun {
		return bulkStatusWouldRun, bulkActionRebuildBase
	}
	if _, err := rt.queueBaseRebuild(ctx, st, deploy.HeldRequest{BulkRebuild: true}); errors.Is(err, errBaseRebuildRaced) {
		return bulkStatusSkipped, baseRebuildMessages[baseRebuildPending]
	} else if err != nil {
		return fail("queue rebuild", err)
	}
	return bulkStatusOK, ""
}

func isBulkRebuild(a store.DeployAttempt) bool {
	hr, ok := queuedRequest(a)
	return ok && hr.BulkRebuild
}

func bulkRebuildApps(as []store.DeployAttempt) []string {
	var out []string
	for _, a := range as {
		if isBulkRebuild(a) {
			out = append(out, a.ServiceName)
		}
	}
	return out
}

func rebuildsLast(a, b store.DeployAttempt) int {
	switch x, y := isBulkRebuild(a), isBulkRebuild(b); {
	case x == y:
		return 0
	case x:
		return 1
	default:
		return -1
	}
}

// rebuildSlotsFull bounds running rebuilds by bulk.concurrency and keeps one
// global and one project deploy slot free of them, unless the cap is one.
func (rt *Router) rebuildSlotsFull(ctx context.Context, app string, rebuilding []string) bool {
	if len(rebuilding) >= rt.bulkLimit(ctx, runtimesettings.KeyBulkConcurrency) {
		return true
	}
	if limit := rt.deployCap(ctx); limit > 1 && len(rebuilding) >= limit-1 {
		return true
	}
	if rt.runtimeSettings == nil || rt.apps == nil {
		return false
	}
	limit := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDeployMaxConcurrentPerProject)
	return limit > 1 && projectFull(limit-1, func(name string) string { return rt.serviceProject(ctx, name) }, app, rebuilding)
}

// needsRiskyApproval reports whether a deploy of svc waits for a second admin.
func (rt *Router) needsRiskyApproval(ctx context.Context, svc store.DesiredService) (bool, error) {
	if svc.EnvironmentID == "" || rt.environments == nil {
		return false, nil
	}
	env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load environment: %w", err)
	}
	return rt.deployNeedsApproval(ctx, env), nil
}

// supersedeRebuilds replaces the queued bulk rebuild of name with the newer deploy newID.
func (rt *Router) supersedeRebuilds(ctx context.Context, name, newID string) {
	queued, err := rt.deploySafety.ListQueuedDeployAttempts(ctx)
	if err != nil {
		rt.logger.Warn("api: bulk rebuild: list queued for supersede failed", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	for _, a := range queued {
		if a.ID != newID && a.ServiceName == name && isBulkRebuild(a) {
			rt.supersedeRebuild(ctx, a.ID, newID)
		}
	}
}

func (rt *Router) supersedeRebuild(ctx context.Context, id, newID string) {
	if _, err := rt.deploySafety.SupersedeQueuedDeployAttempt(ctx, id, newID, time.Now()); err != nil {
		rt.logger.Warn("api: bulk rebuild: supersede failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
	}
}

// dropRefusedRebuild ends a waiting rebuild that a newer deploy replaced or that
// is no longer allowed, and reports whether it must not start now. It rechecks
// at start so it never undoes a rollback or a deploy that took another path.
func (rt *Router) dropRefusedRebuild(ctx context.Context, a store.DeployAttempt) bool {
	unreadable := func(err error) bool {
		rt.logger.Warn("api: bulk rebuild: start check failed, keeping it queued", slog.String("attempt_id", a.ID), slog.String("name", a.ServiceName), slog.String("error", err.Error()))
		return true
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, a.ServiceName)
	if err != nil {
		return unreadable(err)
	}
	for _, o := range attempts {
		if o.ID != a.ID && o.Status != store.DeployAttemptStatusRefused && o.StartedAt.After(a.StartedAt) && !isBulkRebuild(o) {
			rt.supersedeRebuild(ctx, a.ID, o.ID)
			return true
		}
	}
	svc, err := rt.apps.GetDesiredService(ctx, a.ServiceName)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		return unreadable(err)
	}
	why := rt.retryStartRefusal(ctx, a)
	hr, _ := queuedRequest(a)
	switch {
	case why != "":
	case svc == nil || svc.Image != hr.Image:
		why = "the running image changed"
	default:
		risky, err := rt.needsRiskyApproval(ctx, *svc)
		if err != nil {
			return unreadable(err)
		}
		if risky {
			why = "needs deploy approval"
		}
	}
	if ps, ok := rt.apps.(appProtectionStore); ok && why == "" {
		p, err := ps.GetAppProtection(ctx, a.ServiceName)
		if err != nil {
			return unreadable(err)
		}
		if p != nil {
			why = "protected app"
		}
	}
	if why == "" && hr.AutoRebuild {
		if why, err = rt.autoRebuildStartRefusal(ctx, a.ServiceName, time.Now()); err != nil {
			return unreadable(err)
		}
	}
	if why == "" {
		return false
	}
	rt.logger.Info("api: bulk rebuild: dropped", slog.String("attempt_id", a.ID), slog.String("name", a.ServiceName), slog.String("why", why))
	if _, err := rt.deploySafety.CancelDeployAttempt(ctx, a.ID, store.DeployAttemptStatusQueued, why, time.Now()); err != nil {
		rt.logger.Warn("api: bulk rebuild: cancel failed", slog.String("attempt_id", a.ID), slog.String("error", err.Error()))
	}
	return true
}

// baseImageAttentionItems is one item naming every visible app that needs a rebuild.
func (rt *Router) baseImageAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.baseImages == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	names, securityFix, err := rt.appsWithBaseUpdate(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list base image updates failed", slog.String("error", err.Error()))
		return nil
	}
	visible := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !canSee(n) })
	if len(visible) == 0 {
		return nil
	}
	severity := attention.Info
	// The fix flag covers all apps, so claim it only when the caller sees them all.
	if securityFix && len(visible) == len(names) {
		severity = attention.Warning
	}
	joined := strings.Join(visible, ",")
	return []attention.Item{feedItem(severity, attention.KindBaseImageRebuild, "base-images",
		keysTitle("Apps to rebuild", visible), map[string]string{"apps": joined, "count": strconv.Itoa(len(visible))})}
}
