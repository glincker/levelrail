package api

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	summaryWarmFirstDelay  = 2 * time.Second
	summaryWarmIdleRecheck = 30 * time.Second
)

// StartSummaryWarmer keeps the shared posture cache fresh from one goroutine
// that ends with ctx, so the first page bundle after idle or a restart is warm.
func (rt *Router) StartSummaryWarmer(ctx context.Context) {
	// ref: 5bff2989ed38
	go func() {
		wait := summaryWarmFirstDelay
		for {
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			wait = rt.warmSummariesOnce(ctx)
		}
	}()
}

// warmSummariesOnce refreshes once and returns the wait before the next run.
// The enabled setting turns warming off and is rechecked, so a live change applies.
func (rt *Router) warmSummariesOnce(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return summaryWarmIdleRecheck
	}
	d := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyShellWarmInterval)
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyShellWarmEnabled) || d <= 0 {
		return summaryWarmIdleRecheck
	}
	cctx, cancel := context.WithTimeout(ctx, fleetSummaryComputeBound)
	defer cancel()
	rt.posture(cctx, time.Now())
	return d
}
