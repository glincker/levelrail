package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type rolloutObservable interface {
	SetRolloutObserver(obs store.RolloutObserver)
}

// watchRollouts sends deploy outcome notifications from the rollout result.
func (rt *Router) watchRollouts() {
	// ref: bfc07477b7ed
	s, ok := rt.deployAttempts.(rolloutObservable)
	if !ok || rt.deployNotifier == nil {
		return
	}
	s.SetRolloutObserver(func(ctx context.Context, attemptID string) {
		// Sends must not hold up the reconcile pass that saw the result.
		ctx = context.WithoutCancel(ctx)
		go func() {
			defer func() {
				if p := recover(); p != nil {
					rt.logger.Error("api: announce rollout panicked", slog.String("attempt_id", attemptID), slog.Any("panic", p))
				}
			}()
			limit := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyAlertsDeployOutcomeTimeoutSeconds)) * time.Second
			sendCtx, cancel := context.WithTimeout(ctx, limit)
			defer cancel()
			rt.announceRollout(sendCtx, attemptID)
		}()
	})
}

func (rt *Router) announceRollout(ctx context.Context, attemptID string) {
	a, err := rt.deployAttempts.GetDeployAttempt(ctx, attemptID)
	if err != nil {
		rt.logger.Warn("api: announce rollout: load attempt failed", slog.String("attempt_id", attemptID), slog.String("error", err.Error()))
		return
	}
	if lifecycleSource(a.Source) {
		return
	}
	ev := alerting.DeployOutcome{AppName: a.ServiceName, Image: a.Image, AttemptID: a.ID}
	if a.Status == store.DeployAttemptStatusFailed {
		// The reconciler can go on to fail older rows of the same image; only the latest deploy counts.
		if rt.newerDeployExists(ctx, *a) {
			return
		}
		ev.Error = a.Error
	} else {
		ev.Succeeded = true
		ev.ReleaseNotes = rt.releaseNotesForDeploy(ctx, a.ServiceName, a.Source)
		if a.CommitSHA != "" {
			ev.ReleaseNotes = joinReleaseNotes(ev.ReleaseNotes, rt.changeSummaryFor(ctx, a.ServiceName, a.ID))
		}
	}
	rt.deployNotifier.Dispatch(ctx, resourceIDForApp(a.ServiceName), ev)
}

// lifecycleSource reports rows that restart, start or stop a release rather than deploy one.
func lifecycleSource(source string) bool {
	return source == store.DeployAttemptSourceRestart || source == store.DeployAttemptSourceStart || source == store.DeployAttemptSourceStop
}

// newerDeployExists is false when the list cannot be read, so the failure is still sent.
func (rt *Router) newerDeployExists(ctx context.Context, a store.DeployAttempt) bool {
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, a.ServiceName)
	if err != nil {
		rt.logger.Warn("api: announce rollout: list attempts failed", slog.String("attempt_id", a.ID), slog.String("error", err.Error()))
		return false
	}
	for _, o := range attempts {
		if o.ID != a.ID && o.StartedAt.After(a.StartedAt) && !lifecycleSource(o.Source) {
			return true
		}
	}
	return false
}
