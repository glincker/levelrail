package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

const (
	appBucketRunning   = "running"
	appBucketDeploying = "deploying"
	appBucketFailing   = "failing"
	appBucketStopped   = "stopped"
	appBucketAsleep    = "asleep"
)

// withSleepStatus names a sleeping app Asleep, so it never reads as stopped by hand; a failure still wins.
func withSleepStatus(sum appStatusSummary, sleeping bool) appStatusSummary {
	if !sleeping || sum.Variant == "destructive" {
		return sum
	}
	return appStatusSummary{Label: asleepStatusLabel, Variant: "muted"}
}

func (rt *Router) sleepingApps(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	if rt.appSleep == nil {
		return out, nil
	}
	rows, err := rt.appSleep.ListAppSleep(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range rows {
		if a.Sleeping {
			out[a.ServiceName] = true
		}
	}
	return out, nil
}

// appStatusBucket mirrors the web list's statusBucket so server filters and client chips agree.
func appStatusBucket(sum appStatusSummary) string {
	switch {
	case sum.Label == asleepStatusLabel:
		return appBucketAsleep
	case sum.Variant == "success":
		return appBucketRunning
	case sum.Variant == "destructive":
		return appBucketFailing
	case sum.Label == "Stopped", sum.Label == "Not deployed":
		return appBucketStopped
	default:
		return appBucketDeploying
	}
}

func (rt *Router) appStatusBuckets(ctx context.Context, svcs []store.DesiredService) (map[string]string, error) {
	sums, err := rt.appStatusSummaries(ctx, svcs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(sums))
	for name, sum := range sums {
		out[name] = appStatusBucket(sum)
	}
	return out, nil
}

// appStatusSummaries gives each app the status the app list shows for it.
func (rt *Router) appStatusSummaries(ctx context.Context, svcs []store.DesiredService) (map[string]appStatusSummary, error) {
	controllers := make([]string, len(svcs))
	for i, s := range svcs {
		controllers[i] = applicationControllerName(s.Name)
	}
	conds, err := rt.deploys.GetConditionsForControllers(ctx, controllers)
	if err != nil {
		return nil, err
	}
	sleeping, err := rt.sleepingApps(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]appStatusSummary, len(svcs))
	for _, s := range svcs {
		conditions := conds[applicationControllerName(s.Name)]
		if cond := rt.crossNodeIngressAppCondition(ctx, s); cond != nil {
			conditions = append(conditions, *cond)
		}
		out[s.Name] = withSleepStatus(summarizeAppConditions(conditions), sleeping[s.Name])
	}
	return out, nil
}

// appStatusOf is nil when the status cannot be read, so one app's page still loads.
func (rt *Router) appStatusOf(ctx context.Context, svc store.DesiredService) *appStatusSummary {
	sums, err := rt.appStatusSummaries(ctx, []store.DesiredService{svc})
	if err != nil {
		rt.logger.Warn("api: get app: load status failed", slog.String("app", svc.Name), slog.String("error", err.Error()))
		return nil
	}
	sum := withCause(sums[svc.Name])
	return &sum
}

// restrictToStatus narrows canRead to apps in the given status bucket; the
// result is always reported as filtered because DB paging cannot see status.
func (rt *Router) restrictToStatus(r *http.Request, fs appFilterStore, f store.AppListFilter, bucket string, canRead func(string) bool) (func(string) bool, bool, error) {
	f.Limit, f.Offset = 0, 0
	ctx := r.Context()
	svcs, err := rt.snapshotAppHeads(r, fs, f)
	if err != nil {
		return nil, false, err
	}
	visible := svcs[:0:0]
	for _, s := range svcs {
		if canRead(s.Name) {
			visible = append(visible, s)
		}
	}
	buckets, err := rt.cachedAppStatusBuckets(ctx, visible)
	if err != nil {
		return nil, false, err
	}
	return func(name string) bool { return buckets[name] == bucket }, true, nil
}
