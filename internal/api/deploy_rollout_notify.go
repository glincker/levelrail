package api

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

type rolloutObservable interface {
	SetRolloutObserver(obs store.RolloutObserver)
}

// watchRollouts sends deploy outcome notifications from the rollout result.
func (rt *Router) watchRollouts() {
	s, ok := rt.deployAttempts.(rolloutObservable)
	if !ok || rt.deployNotifier == nil {
		return
	}
	s.SetRolloutObserver(func(ctx context.Context, attemptID string) {
		// Sends must not hold up the reconcile pass that saw the result.
		go rt.announceRollout(context.WithoutCancel(ctx), attemptID)
	})
}

func (rt *Router) announceRollout(ctx context.Context, attemptID string) {
	a, err := rt.deployAttempts.GetDeployAttempt(ctx, attemptID)
	if err != nil {
		rt.logger.Warn("api: announce rollout: load attempt failed", slog.String("attempt_id", attemptID), slog.String("error", err.Error()))
		return
	}
	if a.Source == store.DeployAttemptSourceRestart || a.Source == store.DeployAttemptSourceStart {
		return
	}
	ev := alerting.DeployOutcome{AppName: a.ServiceName, Image: a.Image, AttemptID: a.ID}
	if a.Status == store.DeployAttemptStatusFailed {
		// The reconciler can go on to fail older rows of the same image; only the latest deploy counts.
		if _, newer := rt.newerAttemptThan(ctx, a.ServiceName, a.ID, a.StartedAt); newer {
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
