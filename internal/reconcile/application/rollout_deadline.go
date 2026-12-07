package application

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/rolloutpolicy"
	"github.com/glincker/levelrail/internal/store"
)

// carryClock copies the deadline and min ready clocks from the last recorded
// progress of the same release, so a resumed pass keeps counting, while a new
// image or redeploy starts from zero.
func (c *Controller) carryClock(p *rolloutpolicy.Progress, now time.Time) {
	if prev, ok := rolloutpolicy.Lookup(c.serviceName); ok && prev.Active && prev.Release == p.Release && !prev.StartedAt.IsZero() {
		p.StartedAt, p.PausedAt, p.PausedFor, p.WaveReadyAt = prev.StartedAt, prev.PausedAt, prev.PausedFor, prev.WaveReadyAt
		return
	}
	p.StartedAt = now
}

// deadlineBlocked reports whether release already failed its progress
// deadline; that release starts no more replicas until a new deploy.
func (c *Controller) deadlineBlocked(release string) bool {
	prev, ok := rolloutpolicy.Lookup(c.serviceName)
	return ok && prev.Phase == rolloutpolicy.PhaseFailed && prev.Reason == deploysafety.ReasonProgressDeadline && prev.Release == release
}

// failPastDeadline stops a rollout that ran out of time: the failure is
// recorded like a readiness failure, so the previous release stays up and
// the existing rollback path takes over.
func (c *Controller) failPastDeadline(ctx context.Context, desired *store.DesiredService, deadline time.Duration) error {
	err := fmt.Errorf("rollout did not finish within its progress deadline of %s", deadline)
	reason := deploysafety.ReasonProgressDeadline
	c.recordGate(ctx, desired, c.serviceName, deploysafety.PhaseReadiness, deploysafety.StatusFailed, reason, err.Error())
	c.recordRolloutFailure(ctx, desired, err)
	c.markGateFailure(ctx, desired, reason)
	return err
}

// minReadyGate decides whether the wave before lo has stayed ready long
// enough. It never sleeps: wait > 0 asks for a requeue after that long.
func (c *Controller) minReadyGate(ctx context.Context, prevWave []string, p *rolloutpolicy.Progress, now time.Time, minReady time.Duration) (wait time.Duration, err error) {
	if minReady <= 0 || p.WaveReadyAt.IsZero() {
		return 0, nil
	}
	if !rolloutpolicy.ReadyLongEnough(p.WaveReadyAt, now, minReady) {
		return p.WaveReadyAt.Add(minReady).Sub(now), nil
	}
	for _, name := range prevWave {
		st, ierr := c.inspectByName(ctx, name)
		if ierr != nil {
			return 0, fmt.Errorf("inspect %q after min ready: %w", name, ierr)
		}
		if st == nil || !st.Running {
			return 0, fmt.Errorf("replica %q did not stay ready for %s", name, minReady)
		}
	}
	p.WaveReadyAt = time.Time{}
	return 0, nil
}

// minReadyResult requeues the pass once the current wave has been ready for min ready.
func minReadyResult(wave, waves int, wait time.Duration) reconcile.Result {
	return reconcile.Result{
		Conditions: []reconcile.Condition{{
			Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: reasonRolloutMinReady,
			Message: fmt.Sprintf("wave %d of %d is ready, waiting %s of min ready before the next wave", wave, waves, wait.Round(time.Millisecond)),
		}},
		RequeueAfter: wait,
		KeyOnly:      true,
	}
}

const reasonRolloutMinReady = "RolloutMinReady"
