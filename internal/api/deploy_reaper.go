package api

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type deployReapStore interface {
	ReapDeployAttempt(ctx context.Context, a store.DeployAttempt, reason string, now time.Time) (string, bool, error)
}

// deployReaper remembers which goroutines own attempts the cancel registry does not track,
// and since when a running attempt has looked ownerless or busy.
type deployReaper struct {
	mu       sync.Mutex
	owned    map[string]int
	external []func(id string) bool
	orphaned map[string]time.Time
	working  map[string]time.Time
	waits    map[string]string
	bounds   map[string]time.Duration
}

// noteWaiting reports id as waiting for reason until the returned func is called.
func (r *deployReaper) noteWaiting(id, reason string) func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.waits == nil {
		r.waits = map[string]string{}
	}
	r.waits[id] = reason
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.waits, id)
	}
}

func (r *deployReaper) waitReason(id string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	reason, ok := r.waits[id]
	return reason, ok
}

// setBound replaces the build timeout as the base of id's working bound until released.
func (r *deployReaper) setBound(id string, d time.Duration) func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.bounds == nil {
		r.bounds = map[string]time.Duration{}
	}
	r.bounds[id] = d
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.bounds, id)
	}
}

func (r *deployReaper) bound(id string) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bounds[id]
}

// ownAttempt marks id as worked on until the returned release is called.
func (rt *Router) ownAttempt(id string) func() {
	// ref: 2a744b56039f
	r := &rt.reaper
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.owned == nil {
		r.owned = map[string]int{}
	}
	r.owned[id]++
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.owned[id]--; r.owned[id] <= 0 {
			delete(r.owned, id)
		}
	}
}

// AddDeployOwner registers another component that runs deploy attempts in this process.
func (rt *Router) AddDeployOwner(owns func(id string) bool) {
	rt.reaper.mu.Lock()
	defer rt.reaper.mu.Unlock()
	rt.reaper.external = append(rt.reaper.external, owns)
}

func (rt *Router) attemptOwned(a store.DeployAttempt) bool {
	if rt.cancels.Has(a.ID) {
		return true
	}
	rt.buildStartMu.Lock()
	starting := rt.startingDeploys[a.ServiceName] > 0
	rt.buildStartMu.Unlock()
	rt.reaper.mu.Lock()
	defer rt.reaper.mu.Unlock()
	if starting || rt.reaper.owned[a.ID] > 0 {
		return true
	}
	for _, owns := range rt.reaper.external {
		if owns(a.ID) {
			return true
		}
	}
	return false
}

// ownedOverdueAfter is the longest an owned attempt may work, or 0 for no bound.
func (rt *Router) ownedOverdueAfter(ctx context.Context, id, app string) time.Duration {
	allowance := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDeployRolloutAllowanceSeconds)) * time.Second
	timeout := rt.appBuildTimeout(ctx, app)
	if own := rt.reaper.bound(id); own > 0 {
		timeout = own
	}
	if allowance <= 0 || timeout <= 0 {
		return 0
	}
	return timeout + allowance
}

func (rt *Router) appBuildTimeout(ctx context.Context, app string) time.Duration {
	base, _ := resolveBuildLimits(ctx, rt.buildPerf, build.LimitsFromEnv(os.LookupEnv))
	eff, _ := resolveAppBuildLimits(ctx, rt.buildPerf, base, app)
	return eff.Timeout
}

// ReapDeploys finishes running attempts nothing in this process owns once they have looked
// that way for the orphan grace, and owned ones that outran their bound.
func (rt *Router) ReapDeploys(ctx context.Context, now time.Time) {
	st, ok := rt.deployAttempts.(deployReapStore)
	if !ok || rt.deploySafety == nil || rt.shutdown.isDraining() {
		return
	}
	running, err := rt.deploySafety.ListRunningDeployAttempts(ctx)
	if err != nil {
		rt.logger.Warn("api: deploy reaper: list running failed", slog.String("error", err.Error()))
		return
	}
	grace := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDeployOrphanGraceSeconds)) * time.Second
	orphaned, working := map[string]time.Time{}, map[string]time.Time{}
	reaped := false
	for _, a := range running {
		reason := ""
		_, waiting := rt.buildWaiting(a)
		switch {
		case waiting:
			// A bounded wait ends itself and never counts against the working time.
		case !rt.attemptOwned(a):
			since := rt.reaper.seen(rt.reaper.orphaned, a.ID, now)
			orphaned[a.ID] = since
			if now.Sub(since) >= grace && now.Sub(a.StartedAt) >= grace {
				reason = store.DeployReasonOrphaned + "; deploy it again to retry"
			}
		default:
			since := rt.reaper.seen(rt.reaper.working, a.ID, now)
			working[a.ID] = since
			if bound := rt.ownedOverdueAfter(ctx, a.ID, a.ServiceName); bound > 0 && now.Sub(since) >= bound {
				reason = store.DeployReasonStalled
			}
		}
		if reason != "" && rt.reap(ctx, st, a, reason, now) {
			reaped = true
		}
	}
	rt.reaper.mu.Lock()
	rt.reaper.orphaned, rt.reaper.working = orphaned, working
	rt.reaper.mu.Unlock()
	if reaped {
		rt.DrainDeployQueue(ctx)
	}
}

func (r *deployReaper) seen(m map[string]time.Time, id string, now time.Time) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := m[id]; ok {
		return t
	}
	return now
}

func (rt *Router) reap(ctx context.Context, st deployReapStore, a store.DeployAttempt, reason string, now time.Time) bool {
	outcome, moved, err := st.ReapDeployAttempt(ctx, a, reason, now)
	if err != nil {
		rt.logger.Error("api: deploy reaper: settle failed", slog.String("attempt_id", a.ID), slog.String("error", err.Error()))
	}
	if !moved {
		return false
	}
	// The row is settled first, so a stuck goroutine that wakes up cannot relabel it as canceled by a person.
	rt.cancels.Cancel(a.ID, "system")
	rt.logger.Warn("api: deploy reaper: settled a stuck deploy", slog.String("attempt_id", a.ID), slog.String("name", a.ServiceName), slog.String("outcome", outcome), slog.String("reason", reason))
	if events, ok := rt.deployAttempts.(interface {
		AddAppEvent(ctx context.Context, e store.AppEvent) error
	}); ok {
		e := store.AppEvent{AppName: a.ServiceName, Kind: store.AppEventDeployInterrupted, Actor: appEventActorSystem, Title: "Stuck deploy " + a.ID + " was closed", Detail: reason}
		if err := events.AddAppEvent(ctx, e); err != nil {
			rt.logger.Warn("api: deploy reaper: record event failed", slog.String("error", err.Error()))
		}
	}
	return true
}

// buildAndDeploy turns a pipeline panic into an error, so a handler goroutine still finishes its attempt.
func (rt *Router) buildAndDeploy(ctx context.Context, req deploy.Request, progress func(build.ProgressEvent)) (tag string, err error) {
	defer func() {
		if p := recover(); p != nil {
			rt.logger.Error("api: deploy panicked", slog.String("name", req.ServiceName), slog.Any("panic", p))
			err = fmt.Errorf("deploy panicked: %v", p)
		}
	}()
	rt.logDroppedLinks(req.SourceDir, progress)
	return rt.builder.Deploy(ctx, req, progress)
}
