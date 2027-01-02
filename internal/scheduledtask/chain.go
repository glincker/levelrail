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
	var svc *store.DesiredService
	err := r.retryClaimed(ctx, task, func(ctx context.Context) (err error) {
		svc, err = r.Apps.GetDesiredService(ctx, task.ServiceName)
		return err
	})
	if err != nil {
		return r.recordLoadFailure(ctx, task, fmt.Sprintf("load app %q: %v", task.ServiceName, err))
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

// finalAttemptTimeout bounds each store call made once shutdown has begun.
const finalAttemptTimeout = 5 * time.Second

// retryClaimed retries fn within the job retry limits: a claimed fire cannot be fired again.
// Shutdown ends the wait, after which fn gets one last bounded attempt.
func (r *Runner) retryClaimed(ctx context.Context, task store.ScheduledTask, fn func(context.Context) error) error {
	stop := r.Shutdown
	if stop == nil {
		stop = context.Background()
	}
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(stop, cancel)()
	try := func() error {
		if stop.Err() == nil {
			return fn(ctx)
		}
		last, done := context.WithTimeout(ctx, finalAttemptTimeout)
		defer done()
		return fn(last)
	}
	err := try()
	for attempt := 1; err != nil && attempt <= r.limits().MaxRetries && stop.Err() == nil; attempt++ {
		if serr := r.sleep(waitCtx, r.backoff(task, attempt)); serr != nil && stop.Err() == nil {
			break
		}
		err = try()
	}
	return err
}

// recordLoadFailure writes the failed run; the fixed run ID keeps retries from adding a second row.
func (r *Runner) recordLoadFailure(ctx context.Context, task store.ScheduledTask, message string) error {
	id, err := NewRunID()
	if err != nil {
		return err
	}
	now := r.now()
	row := store.ScheduledTaskRun{
		ID: id, TaskID: task.ID, ServiceName: task.ServiceName, Trigger: store.ScheduledTaskTriggerChain,
		Status: store.ScheduledTaskStatusFailed, StartedAt: now, FinishedAt: &now, Mode: modeOf(task), Message: message,
	}
	if err := r.retryClaimed(ctx, task, func(ctx context.Context) error { return r.History.CreateScheduledTaskRun(ctx, row) }); err != nil {
		return fmt.Errorf("scheduledtask: record failed chain run for %q: %w", task.ID, err)
	}
	return r.retryClaimed(ctx, task, func(ctx context.Context) error { return r.record(ctx, task.ID, row.Status, message) })
}
