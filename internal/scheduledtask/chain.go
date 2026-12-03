package scheduledtask

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// chainStore is the optional store surface for job chains; *store.DB has it.
type chainStore interface {
	ListScheduledTaskChains(ctx context.Context) (map[string]string, error)
	ListScheduledTasksForService(ctx context.Context, serviceName string) ([]store.ScheduledTask, error)
	ClaimScheduledTaskChainFire(ctx context.Context, id, upstreamRunID string, at time.Time) (bool, error)
}

// fireFollowers starts the jobs chained after task once its run runID
// succeeded. Retries live inside one run, so this happens once per success.
func (r *Runner) fireFollowers(ctx context.Context, task store.ScheduledTask, runID string) {
	// ref: 9b01fdc0ffbb
	cs, ok := r.History.(chainStore)
	if !ok || runID == "" {
		return
	}
	warn := func(what, id string, err error) {
		r.log().Warn("scheduledtask: chain: "+what, slog.String("task_id", id), slog.String("error", err.Error()))
	}
	chains, err := cs.ListScheduledTaskChains(ctx)
	if err != nil {
		warn("list chains failed", task.ID, err)
		return
	}
	if len(chains) == 0 {
		return
	}
	tasks, err := cs.ListScheduledTasksForService(ctx, task.ServiceName)
	if err != nil {
		warn("list followers failed", task.ID, err)
		return
	}
	for _, next := range tasks {
		if chains[next.ID] != task.ID || !next.Enabled {
			continue
		}
		claimed, err := cs.ClaimScheduledTaskChainFire(ctx, next.ID, runID, r.now())
		if err != nil {
			warn("claim failed", next.ID, err)
			continue
		}
		if !claimed {
			continue
		}
		if err := r.startFollower(ctx, next); err != nil {
			warn("start failed", next.ID, err)
		}
	}
}

// startFollower checks exec access at fire time for every mode, then starts the run.
func (r *Runner) startFollower(ctx context.Context, task store.ScheduledTask) error {
	trig := Trigger{Kind: store.ScheduledTaskTriggerChain}
	svc, err := r.Apps.GetDesiredService(ctx, task.ServiceName)
	if err != nil {
		return fmt.Errorf("load app %q: %w", task.ServiceName, err)
	}
	if !svc.ExecEnabled {
		return r.settleWithoutRunning(ctx, task, trig, store.ScheduledTaskStatusFailed,
			fmt.Sprintf("refused: exec access is disabled for app %q; enable it with PUT /api/v1/apps/%s/exec-access", task.ServiceName, task.ServiceName))
	}
	if r.Paused != nil {
		if reason := r.Paused(ctx, task); reason != "" {
			return r.settleWithoutRunning(ctx, task, trig, store.ScheduledTaskStatusSkippedFreeze, reason)
		}
	}
	_, err = r.Start(ctx, task, trig.Kind)
	return err
}
