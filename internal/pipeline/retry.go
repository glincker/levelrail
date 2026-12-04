package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/glincker/levelrail/internal/store"
)

// Errors for per-job retry and cancel, mapped to HTTP statuses by the API.
var (
	ErrRunActive        = errors.New("pipeline: run is still active")
	ErrRunFinished      = errors.New("pipeline: run already finished")
	ErrRunHeld          = errors.New("pipeline: run is held or was rejected, decide the hold first")
	ErrJobNotFound      = errors.New("pipeline: job not found in run")
	ErrNotRetryable     = errors.New("pipeline: job did not fail or get cancelled")
	ErrNotCancellable   = errors.New("pipeline: job already finished")
	ErrRetryUnsupported = errors.New("pipeline: store cannot reopen runs")
)

// jobReopener is the optional store capability retry needs.
type jobReopener interface {
	ReopenPipelineRun(ctx context.Context, runID string, jobIDs []string, reason string) error
}

// RerunFailed re-runs every job of a finished run that did not succeed,
// plus whatever depends on them. Succeeded jobs keep their outputs and
// stored artifacts. It returns the keys of the jobs that run again.
func (e *Engine) RerunFailed(ctx context.Context, runID string) ([]string, error) {
	run, jobs, err := e.loadFinished(ctx, runID)
	if err != nil {
		return nil, err
	}
	var seeds []string
	for _, j := range jobs {
		if j.Status != store.PipelineStatusSucceeded {
			seeds = append(seeds, baseJobName(j.Key))
		}
	}
	if len(seeds) == 0 {
		return nil, ErrNotRetryable
	}
	return e.reopen(ctx, run, jobs, seeds, "rerun of failed jobs")
}

// RetryJob re-runs one failed or cancelled job and its dependents. Every
// attempt starts a new job goroutine, so secrets and OIDC tokens are
// resolved again and nothing from the earlier attempt is reused.
func (e *Engine) RetryJob(ctx context.Context, runID, jobKey string) ([]string, error) {
	run, jobs, err := e.loadFinished(ctx, runID)
	if err != nil {
		return nil, err
	}
	targets := matchJobs(jobs, jobKey)
	if len(targets) == 0 {
		return nil, ErrJobNotFound
	}
	ok := false
	for _, j := range targets {
		if j.Status == store.PipelineStatusFailed || j.Status == store.PipelineStatusCancelled {
			ok = true
		}
	}
	if !ok {
		return nil, ErrNotRetryable
	}
	return e.reopen(ctx, run, jobs, []string{baseJobName(targets[0].Key)}, "retry of job "+jobKey)
}

// CancelJob cancels one job and every job that depends on it. Siblings
// that do not depend on it keep running.
func (e *Engine) CancelJob(ctx context.Context, runID, jobKey string) error {
	run, err := e.cfg.Store.GetPipelineRun(ctx, runID)
	if err != nil {
		return err
	}
	if store.IsPipelineTerminal(run.Status) {
		return ErrRunFinished
	}
	jobs, err := e.cfg.Store.ListPipelineJobs(ctx, runID)
	if err != nil {
		return err
	}
	targets := matchJobs(jobs, jobKey)
	if len(targets) == 0 {
		return ErrJobNotFound
	}
	set, err := downstream(jobs, []string{baseJobName(targets[0].Key)})
	if err != nil {
		return err
	}
	var open []store.PipelineJob
	for _, j := range jobs {
		if set[baseJobName(j.Key)] && !store.IsPipelineTerminal(j.Status) {
			open = append(open, j)
		}
	}
	if len(open) == 0 {
		return ErrNotCancellable
	}
	for _, j := range leafFirst(open) {
		if j.Status == store.PipelineStatusRunning && e.cancelledBefore(j.ID, run.CancelRequested) {
			e.abortFinally(j.ID)
		}
		e.cancelOne(ctx, run, j, errJobCancelled, "job cancelled")
	}
	e.Nudge()
	return nil
}

// leafFirst orders jobs so dependents come before what they need, which
// keeps the scheduler from launching a dependent of a just-cancelled job.
func leafFirst(open []store.PipelineJob) []store.PipelineJob {
	needs := map[string][]string{}
	for _, j := range open {
		var n []string
		_ = json.Unmarshal([]byte(j.NeedsJSON), &n)
		needs[j.ID] = n
	}
	var out []store.PipelineJob
	left := slices.Clone(open)
	for len(left) > 0 {
		progressed := false
		for i := 0; i < len(left); i++ {
			j := left[i]
			needed := false
			for _, k := range left {
				if k.ID != j.ID && slices.Contains(needs[k.ID], baseJobName(j.Key)) {
					needed = true
					break
				}
			}
			if !needed {
				out = append(out, j)
				left = slices.Delete(left, i, i+1)
				i--
				progressed = true
			}
		}
		if !progressed {
			return append(out, left...)
		}
	}
	return out
}

func (e *Engine) loadFinished(ctx context.Context, runID string) (store.PipelineRun, []store.PipelineJob, error) {
	run, err := e.cfg.Store.GetPipelineRun(ctx, runID)
	if err != nil {
		return run, nil, err
	}
	if !store.IsPipelineTerminal(run.Status) {
		return run, nil, ErrRunActive
	}
	// A retry must not bypass the approval hold a fork run was created under.
	if run.HoldState == store.HoldPending || run.HoldState == store.HoldRejected {
		return run, nil, ErrRunHeld
	}
	jobs, err := e.cfg.Store.ListPipelineJobs(ctx, runID)
	return run, jobs, err
}

func (e *Engine) reopen(ctx context.Context, run store.PipelineRun, jobs []store.PipelineJob, seeds []string, reason string) ([]string, error) {
	ro, ok := e.cfg.Store.(jobReopener)
	if !ok {
		return nil, ErrRetryUnsupported
	}
	set, err := downstream(jobs, seeds)
	if err != nil {
		return nil, err
	}
	var ids, keys []string
	for _, j := range jobs {
		if set[baseJobName(j.Key)] {
			ids = append(ids, j.ID)
			keys = append(keys, j.Key)
		}
	}
	if err := ro.ReopenPipelineRun(ctx, run.ID, ids, reason); err != nil {
		if errors.Is(err, store.ErrPipelineRunActive) {
			return nil, ErrRunActive
		}
		return nil, err
	}
	e.Nudge()
	return keys, nil
}

// matchJobs finds a job by exact key, or every matrix instance by base name.
func matchJobs(jobs []store.PipelineJob, key string) []store.PipelineJob {
	var out []store.PipelineJob
	for _, j := range jobs {
		if j.Key == key {
			return []store.PipelineJob{j}
		}
		if baseJobName(j.Key) == key {
			out = append(out, j)
		}
	}
	return out
}

// downstream returns the base names of seeds and everything that needs them, directly or not.
func downstream(jobs []store.PipelineJob, seeds []string) (map[string]bool, error) {
	needs := map[string][]string{}
	for _, j := range jobs {
		var n []string
		if err := json.Unmarshal([]byte(j.NeedsJSON), &n); err != nil {
			return nil, fmt.Errorf("job %q needs: %w", j.Key, err)
		}
		needs[baseJobName(j.Key)] = n
	}
	set := map[string]bool{}
	for _, s := range seeds {
		set[s] = true
	}
	for changed := true; changed; {
		changed = false
		for name, n := range needs {
			if set[name] {
				continue
			}
			for _, d := range n {
				if set[d] {
					set[name] = true
					changed = true
					break
				}
			}
		}
	}
	return set, nil
}
