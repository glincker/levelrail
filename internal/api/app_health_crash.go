package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// RestartCounter is the restart tracker the crash loop alert is evaluated from.
type RestartCounter interface {
	CountSince(resourceID string, since time.Time) int
}

// SetRestartCounter attaches the shared tracker once boot has built it.
func (rt *Router) SetRestartCounter(c RestartCounter) {
	// ref: 9b60d1e11818
	rt.restartCounter.Store(&c)
}

// crashView reads the same signals the crash loop alert and the quarantine act on.
// Docker's own RestartCount misses every start the reconciler makes.
func (rt *Router) crashView(ctx context.Context, name string, now time.Time) (restarts int, counted, looping bool) {
	id := resourceIDForApp(name)
	tracker := rt.restartCounter.Load()
	var rules []alerting.Rule
	if rt.alertRules != nil {
		for _, resource := range []string{id, alerting.DefaultRuleResource} {
			list, err := rt.alertRules.ListRulesForResource(ctx, resource)
			if err != nil {
				rt.logger.Warn("api: health explain: list rules failed", slog.String("app", name), slog.String("error", err.Error()))
				continue
			}
			rules = append(rules, list...)
		}
	}
	for _, r := range rules {
		if r.Kind != alerting.KindCrashloop {
			continue
		}
		n := 0
		if tracker != nil {
			n = (*tracker).CountSince(id, now.Add(-r.RestartWindow))
			restarts, counted = max(restarts, n), true
		}
		if r.ResourceID != alerting.DefaultRuleResource {
			looping = looping || r.Firing
			continue
		}
		live := rt.RuntimeSettings()
		if r.ID != alerting.DefaultCrashloopRuleID || !live.Bool(ctx, runtimesettings.KeyAlertsDefaultsEnabled) {
			continue
		}
		threshold := live.Int(ctx, runtimesettings.KeyAlertsDefaultCrashLoop)
		if threshold <= 0 {
			threshold = r.RestartCountThreshold
		}
		looping = looping || (threshold > 0 && n >= threshold)
	}
	if held := rt.quarantinedRestarts(ctx, name); held > 0 {
		restarts, counted, looping = max(restarts, held), true, true
	}
	return restarts, counted, looping
}

// quarantinedRestarts is the restart count of name's containers the breaker holds, 0 when none.
func (rt *Router) quarantinedRestarts(ctx context.Context, name string) int {
	q, ok := rt.apps.(interface {
		ListRestartQuarantine(ctx context.Context) ([]store.RestartQuarantine, error)
	})
	if !ok {
		return 0
	}
	rows, err := q.ListRestartQuarantine(ctx)
	if err != nil {
		rt.logger.Warn("api: health explain: list quarantine failed", slog.String("app", name), slog.String("error", err.Error()))
		return 0
	}
	held := 0
	for _, r := range rows {
		if r.AppName == name && application.OwnsContainer(name, r.Container) {
			held = max(held, r.Restarts)
		}
	}
	return held
}
