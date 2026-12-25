package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var errRunCancelled = errors.New("run cancelled")

// errJobCancelled wraps errRunCancelled so every cancel path treats it alike while the reason stays specific.
var errJobCancelled = fmt.Errorf("%w: single job", errRunCancelled)

const reasonTimeout = "run timed out"

// Engine drives pipeline runs from persisted state. Every Tick re-derives
// what to do from the database, so a restart resumes in-flight runs: jobs
// recorded as running with no live goroutine are picked up again.
type Engine struct {
	cfg Config

	base       context.Context
	baseCancel context.CancelFunc
	wg         sync.WaitGroup
	nudge      chan struct{}

	mu     sync.Mutex
	active map[string]context.CancelCauseFunc
	// runJobs remembers launched jobs, so a run deleted underneath them can still be cleaned up.
	runJobs map[string]*runTrace
	// nodeJobs counts running jobs per node for placement.
	nodeJobs map[string]int
	ticks    int
	// waitSeq counts jobs that waited for a node so far this tick, which is their queue position.
	waitSeq int
	idle    atomic.Bool

	// oidcRequests backs the runtime OIDC token request endpoint (see
	// oidc_request.go): one entry per running job that opted into oidc,
	// so a job needing tokens for more than one audience can request
	// each on demand instead of pre-minting every combination.
	oidcRequests *oidcRequestRegistry
	// finally tracks cancels aimed at finally blocks, guarded by mu.
	finally finallyCancels
	// reapingNodes and reapingJobs hold the servers and jobs a service sweep is working on, guarded by mu.
	reapingNodes map[string]bool
	reapingJobs  map[string]bool
}

// New builds an Engine. Call Run to drive it, or Tick from tests.
func New(cfg Config) *Engine {
	cfg.applyDefaults()
	base, cancel := context.WithCancel(context.Background())
	return &Engine{
		cfg: cfg, base: base, baseCancel: cancel, nudge: make(chan struct{}, 1),
		active: map[string]context.CancelCauseFunc{}, runJobs: map[string]*runTrace{}, oidcRequests: newOIDCRequestRegistry(),
		reapingNodes: map[string]bool{}, reapingJobs: map[string]bool{},
	}
}

// Nudge asks the Run loop to tick soon.
func (e *Engine) Nudge() {
	select {
	case e.nudge <- struct{}{}:
	default:
	}
}

// Run ticks every interval while runs are active, and backs off to idleInterval
// when there are none. A Nudge always ticks at once. Interrupted jobs stay
// recorded as running and are resumed by the next process.
func (e *Engine) Run(ctx context.Context, interval, idleInterval time.Duration) error {
	if idleInterval < interval {
		idleInterval = interval
	}
	t := time.NewTimer(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			e.Close()
			return ctx.Err()
		case <-t.C:
		case <-e.nudge:
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
		}
		if err := e.Tick(ctx); err != nil {
			e.cfg.Logger.Warn("pipeline: tick had errors", slog.String("error", err.Error()))
		}
		if e.idle.Load() {
			t.Reset(idleInterval)
		} else {
			t.Reset(interval)
		}
	}
}

// Close interrupts running jobs and waits for them to stop.
func (e *Engine) Close() {
	e.baseCancel()
	e.wg.Wait()
}

// Wait blocks until no job goroutines are running (for tests).
func (e *Engine) Wait() { e.wg.Wait() }

// Tick advances every active run once. Errors from one run never stop the rest.
func (e *Engine) Tick(ctx context.Context) error {
	runs, err := e.cfg.Store.ListActivePipelineRuns(ctx)
	if err != nil {
		return fmt.Errorf("pipeline: list active runs: %w", err)
	}
	e.idle.Store(len(runs) == 0)
	if e.cfg.QueueOrder != nil && len(runs) > 1 {
		runs = e.cfg.QueueOrder(ctx, runs)
	}
	e.waitSeq = 0
	var errs []error
	if err := e.reapDeletedRuns(ctx, runs); err != nil {
		errs = append(errs, err)
	}
	for _, r := range runs {
		if err := e.advance(ctx, r); err != nil {
			errs = append(errs, fmt.Errorf("run %s: %w", r.ID, err))
		}
	}
	e.ticks++
	// The first tick clears what a crashed process left behind.
	if e.ticks == 1 {
		e.reapOrphans(ctx)
	}
	if e.ticks == 1 || e.ticks%60 == 0 {
		e.reapServices(ctx)
	}
	if e.ticks%60 == 0 {
		if _, err := e.cfg.Store.PrunePipelineRuns(ctx, e.cfg.KeepRuns); err != nil {
			errs = append(errs, err)
		}
		e.sweepRetryVolumes(ctx)
		if err := e.sweepArtifacts(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type runTrace struct {
	run  store.PipelineRun
	jobs map[string]store.PipelineJob
}

// traceJob records a launched job. The caller holds mu.
func (e *Engine) traceJob(run store.PipelineRun, j store.PipelineJob) {
	t := e.runJobs[run.ID]
	if t == nil {
		t = &runTrace{run: run, jobs: map[string]store.PipelineJob{}}
		e.runJobs[run.ID] = t
	}
	t.jobs[j.ID] = j
}

// reapDeletedRuns stops and cleans up work whose run row no longer exists, such
// as after a project delete. Volumes go once the job goroutines have exited,
// since a live one still mounts them and could recreate them.
func (e *Engine) reapDeletedRuns(ctx context.Context, active []store.PipelineRun) error {
	listed := make(map[string]bool, len(active))
	for _, r := range active {
		listed[r.ID] = true
	}
	var unlisted []string
	e.mu.Lock()
	for id := range e.runJobs {
		if !listed[id] {
			unlisted = append(unlisted, id)
		}
	}
	e.mu.Unlock()

	var errs []error
	for _, id := range unlisted {
		run, err := e.cfg.Store.GetPipelineRun(ctx, id)
		if err == nil {
			// A finished run has nothing left to trace.
			if store.IsPipelineTerminal(run.Status) {
				e.mu.Lock()
				delete(e.runJobs, id)
				e.mu.Unlock()
			}
			continue
		}
		if !errors.Is(err, store.ErrPipelineRunNotFound) {
			errs = append(errs, fmt.Errorf("pipeline: check run %s: %w", id, err))
			continue
		}
		e.reapRun(ctx, id)
	}
	return errors.Join(errs...)
}

func (e *Engine) reapRun(ctx context.Context, runID string) {
	e.mu.Lock()
	t := e.runJobs[runID]
	if t == nil {
		e.mu.Unlock()
		return
	}
	jobs := make([]store.PipelineJob, 0, len(t.jobs))
	live := map[string]context.CancelCauseFunc{}
	for id, j := range t.jobs {
		jobs = append(jobs, j)
		if cancel, ok := e.active[id]; ok {
			live[id] = cancel
		}
	}
	e.mu.Unlock()

	// A finally block ignores job cancellation, so it is aborted on its own.
	for id, cancel := range live {
		e.abortFinally(id)
		cancel(errRunCancelled)
	}
	if len(live) > 0 {
		return
	}
	for _, j := range jobs {
		e.removeJobContainers(ctx, t.run, j)
		e.forgetFinally(j.ID)
	}
	e.cfg.Logger.Info("pipeline: cleaned up deleted run", slog.String("run_id", runID))
	e.cleanupRun(ctx, t.run, jobs)
}

func (e *Engine) advance(ctx context.Context, run store.PipelineRun) error {
	st := e.cfg.Store
	now := e.cfg.Now()
	def, err := Parse([]byte(run.Definition))
	if err != nil {
		return e.finishRun(ctx, run, store.PipelineStatusFailed, "invalid definition: "+err.Error())
	}

	if run.Status == store.PipelineStatusQueued {
		if run.CancelRequested {
			return e.finishRun(ctx, run, store.PipelineStatusCancelled, "cancelled before start")
		}
		switch run.HoldState {
		case store.HoldPending:
			if run.Reason != holdReason(run.HoldReason) {
				return st.SetPipelineRunStatus(ctx, run.ID, store.PipelineStatusQueued, holdReason(run.HoldReason), nil, nil)
			}
			return nil
		case store.HoldRejected:
			return e.finishRun(ctx, run, store.PipelineStatusCancelled, "rejected by "+run.HoldBy)
		}
		ok, reason, err := e.admit(ctx, run)
		if err != nil {
			return err
		}
		if !ok {
			if run.Reason != reason {
				return st.SetPipelineRunStatus(ctx, run.ID, store.PipelineStatusQueued, reason, nil, nil)
			}
			return nil
		}
		if err := e.checkGrant(ctx, run, def); err != nil {
			return e.finishRun(ctx, run, store.PipelineStatusFailed, "privileged steps refused: "+err.Error())
		}
		rows, err := e.materialize(ctx, run, def)
		if err != nil {
			return e.finishRun(ctx, run, store.PipelineStatusFailed, err.Error())
		}
		if err := st.CreatePipelineJobs(ctx, rows); err != nil {
			return err
		}
		if err := st.SetPipelineRunStatus(ctx, run.ID, store.PipelineStatusRunning, "running", &now, nil); err != nil {
			return err
		}
		run.Status = store.PipelineStatusRunning
		run.StartedAt = &now
		e.reportRun(ctx, run, def, ReportPending, fmt.Sprintf("Run #%d is running", run.Number))
	}

	if run.CancelInProgress && run.ConcurrencyGroup != "" {
		e.cancelOlderInGroup(ctx, run)
	}
	if !run.CancelRequested && def.Timeout > 0 && run.StartedAt != nil && now.Sub(*run.StartedAt) > time.Duration(def.Timeout) {
		if err := st.SetPipelineRunStatus(ctx, run.ID, store.PipelineStatusRunning, reasonTimeout, nil, nil); err != nil {
			return err
		}
		if err := st.RequestPipelineRunCancel(ctx, run.ID); err != nil {
			return err
		}
		run.CancelRequested = true
		run.Reason = reasonTimeout
	}

	jobs, err := st.ListPipelineJobs(ctx, run.ID)
	if err != nil {
		return err
	}
	if run.CancelRequested {
		e.cancelJobs(ctx, run, def, jobs)
	} else if err := e.schedule(ctx, run, def, jobs); err != nil {
		return err
	}

	jobs, err = st.ListPipelineJobs(ctx, run.ID)
	if err != nil {
		return err
	}
	e.progress(run.ID)
	return e.maybeFinish(ctx, run, def, jobs)
}

// admit applies the run's concurrency group: a run starts only when no
// older run in its group is active.
func (e *Engine) admit(ctx context.Context, run store.PipelineRun) (bool, string, error) {
	if run.ConcurrencyGroup == "" {
		return true, "", nil
	}
	group, err := e.cfg.Store.ListPipelineRunsInGroup(ctx, run.ConcurrencyGroup)
	if err != nil {
		return false, "", err
	}
	if len(group) == 0 || group[0].ID == run.ID {
		return true, "", nil
	}
	ahead := group[0]
	if run.CancelInProgress {
		e.cancelRun(ctx, ahead)
		return false, fmt.Sprintf("waiting for cancelled run #%d to finish", ahead.Number), nil
	}
	return false, fmt.Sprintf("queued behind run #%d in concurrency group %q", ahead.Number, run.ConcurrencyGroup), nil
}

func (e *Engine) cancelRun(ctx context.Context, r store.PipelineRun) {
	if r.CancelRequested {
		return
	}
	if err := e.cfg.Store.RequestPipelineRunCancel(ctx, r.ID); err != nil {
		e.cfg.Logger.Warn("pipeline: cancel run failed", slog.String("run_id", r.ID), slog.String("error", err.Error()))
	}
}

func (e *Engine) cancelOlderInGroup(ctx context.Context, run store.PipelineRun) {
	group, err := e.cfg.Store.ListPipelineRunsInGroup(ctx, run.ConcurrencyGroup)
	if err != nil {
		return
	}
	for _, g := range group {
		if g.ID == run.ID {
			return
		}
		e.cancelRun(ctx, g)
	}
}

func (e *Engine) finishRun(ctx context.Context, run store.PipelineRun, status, reason string) error {
	now := e.cfg.Now()
	e.cfg.Logger.Info("pipeline: run finished", slog.String("run_id", run.ID), slog.String("status", status), slog.String("reason", reason))
	if err := e.cfg.Store.SetPipelineRunStatus(ctx, run.ID, status, reason, nil, &now); err != nil {
		return err
	}
	if def, err := Parse([]byte(run.Definition)); err == nil {
		e.reportRun(ctx, run, def, reportStateFor(status), fmt.Sprintf("Run #%d %s", run.Number, status))
	}
	e.progress(run.ID)
	e.startDownstream(ctx, run, status)
	return nil
}

func (e *Engine) maybeFinish(ctx context.Context, run store.PipelineRun, def *Definition, jobs []store.PipelineJob) error {
	if len(jobs) == 0 {
		return nil
	}
	for _, j := range jobs {
		if !store.IsPipelineTerminal(j.Status) {
			return nil
		}
	}
	if e.keepVolumeForRetry(jobs) {
		e.forgetRun(run.ID)
	} else {
		e.cleanupRun(ctx, run, jobs)
	}
	e.enforceCacheCap(ctx)
	if run.CancelRequested {
		if run.Reason == reasonTimeout {
			return e.finishRun(ctx, run, store.PipelineStatusFailed, "run timed out after "+time.Duration(def.Timeout).String())
		}
		return e.finishRun(ctx, run, store.PipelineStatusCancelled, "cancelled")
	}
	for _, j := range jobs {
		if j.Status == store.PipelineStatusFailed {
			if jd := def.Jobs[baseJobName(j.Key)]; jd != nil && jd.ContinueOnError {
				continue
			}
			return e.finishRun(ctx, run, store.PipelineStatusFailed, fmt.Sprintf("job %s failed: %s", j.Key, j.Reason))
		}
	}
	for _, j := range jobs {
		if j.Status == store.PipelineStatusCancelled {
			return e.finishRun(ctx, run, store.PipelineStatusCancelled, fmt.Sprintf("job %s cancelled: %s", j.Key, j.Reason))
		}
	}
	return e.finishRun(ctx, run, store.PipelineStatusSucceeded, "all jobs succeeded")
}

// cancelJobs stops a cancelled run's work: live goroutines are interrupted
// (they record their own cancelled status), orphaned running jobs and
// unstarted jobs are marked directly.
func (e *Engine) cancelJobs(ctx context.Context, run store.PipelineRun, def *Definition, jobs []store.PipelineJob) {
	for _, j := range jobs {
		if e.resumesFinally(j) {
			e.launch(ctx, run, def, j, false)
		}
		e.cancelOne(ctx, run, j, errRunCancelled, "run cancelled")
	}
}

// cancelOne stops a single job: a live goroutine is interrupted and records
// its own result, an orphaned or unstarted job is marked directly.
func (e *Engine) cancelOne(ctx context.Context, run store.PipelineRun, j store.PipelineJob, cause error, reason string) {
	now := e.cfg.Now()
	if store.IsPipelineTerminal(j.Status) {
		return
	}
	e.mu.Lock()
	cancel, live := e.active[j.ID]
	e.mu.Unlock()
	if live {
		cancel(cause)
		return
	}
	// An interrupted finally block is resumed rather than dropped.
	if e.resumesFinally(j) {
		return
	}
	if j.Status == store.PipelineStatusRunning || j.Status == store.PipelineStatusWaitingApproval {
		e.removeJobContainers(ctx, run, j)
	}
	for _, s := range j.Steps {
		if s.Status == store.PipelineStatusRunning || s.Status == store.PipelineStatusWaitingApproval {
			if err := e.cfg.Store.SetPipelineStepStatus(ctx, j.ID, s.Index, store.PipelineStatusCancelled, reason, nil, s.Attempt, nil, &now); err != nil {
				e.cfg.Logger.Warn("pipeline: mark step cancelled failed", slog.String("job_id", j.ID), slog.String("error", err.Error()))
			}
		}
	}
	if err := e.cfg.Store.SetPipelineJobStatus(ctx, j.ID, store.PipelineStatusCancelled, reason, "", j.Attempt, nil, &now); err != nil {
		e.cfg.Logger.Warn("pipeline: mark job cancelled failed", slog.String("job_id", j.ID), slog.String("error", err.Error()))
	}
}
