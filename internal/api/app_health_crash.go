package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// RestartCounter is the restart tracker the crash loop alert is evaluated from.
type RestartCounter interface {
	CountSince(resourceID string, since time.Time) int
}

type containerRestartCounter interface {
	CountContainersSince(names []string, since time.Time) int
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
	healthyFrom, rollback := rt.healthyReleaseSince(ctx, name)
	var current []string
	if rollback {
		current = rt.releaseContainers(ctx, name)
	}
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
		// Restarts from before a release that went healthy say nothing about it.
		from, reset := now.Add(-r.RestartWindow), false
		if healthyFrom.After(from) {
			from, reset = healthyFrom, true
		}
		n := 0
		if tracker != nil {
			n = (*tracker).CountSince(id, from)
			// The rolled back release can keep restarting beside the restored one.
			if c, ok := (*tracker).(containerRestartCounter); ok && reset && len(current) > 0 {
				n = c.CountContainersSince(current, from)
			}
			restarts, counted = max(restarts, n), true
		}
		if r.ResourceID != alerting.DefaultRuleResource {
			// A firing state can predate the reset, so the new count has to confirm it.
			looping = looping || (r.Firing && (!reset || n >= r.RestartCountThreshold))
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

// healthyReleaseSince is when the newest deploy or manual restart became healthy, if it
// is serving; zero otherwise. rollback reports an automatic rollback release.
func (rt *Router) healthyReleaseSince(ctx context.Context, name string) (since time.Time, rollback bool) {
	if rt.deployAttempts == nil {
		return time.Time{}, false
	}
	a, err := rt.latestDeployAttempt(ctx, name)
	if err != nil {
		rt.logger.Warn("api: health explain: latest deploy failed", slog.String("app", name), slog.String("error", err.Error()))
		return time.Time{}, false
	}
	if a == nil || a.Status != store.DeployAttemptStatusSucceeded || a.RolloutState != store.RolloutStateServing || a.FinishedAt == nil {
		return time.Time{}, false
	}
	since, rollback = *a.FinishedAt, a.Source == store.DeployAttemptSourceAutoRollback
	if rt.deployGate == nil {
		return since, rollback
	}
	events, err := rt.deployGate.ListGateEvents(ctx, a.ID)
	if err != nil {
		rt.logger.Warn("api: health explain: list gate events failed", slog.String("deploy", a.ID), slog.String("error", err.Error()))
		return since, rollback
	}
	// An image deploy finishes before its rollout. Only the first cutover counts, so
	// a later recreate cannot hide a crash loop.
	for _, e := range events {
		if e.Phase == deploysafety.PhaseCutover && e.Status == deploysafety.StatusPassed {
			if e.At.After(since) {
				since = e.At
			}
			break
		}
	}
	return since, rollback
}

// releaseContainers are the container names of the release name should be running.
func (rt *Router) releaseContainers(ctx context.Context, name string) []string {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		rt.logger.Warn("api: health explain: load app failed", slog.String("app", name), slog.String("error", err.Error()))
		return nil
	}
	replicas := svc.Replicas
	if replicas <= 0 {
		replicas = store.DefaultReplicas
	}
	names := make([]string, replicas)
	for i := range names {
		names[i] = application.ReplicaContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce, i)
	}
	return names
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
