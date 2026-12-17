package pipeline

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	finallyStatusSuccess   = "success"
	finallyStatusFailure   = "failure"
	finallyStatusCancelled = "cancelled"

	reasonFinallyTimeout = "finally block timed out"
	reasonFinallyAborted = "finally block cancelled"
)

var errFinallyAborted = errors.New("finally block cancelled")

type finallyCancels struct {
	requested map[string]bool
	aborted   map[string]bool
	live      map[string]context.CancelCauseFunc
}

// cancelledBefore records a job cancel and reports whether it was not the first.
func (e *Engine) cancelledBefore(jobID string, runCancelled bool) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.finally.requested == nil {
		e.finally.requested = map[string]bool{}
	}
	again := runCancelled || e.finally.requested[jobID]
	e.finally.requested[jobID] = true
	return again
}

func (e *Engine) abortFinally(jobID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.finally.aborted == nil {
		e.finally.aborted = map[string]bool{}
	}
	e.finally.aborted[jobID] = true
	if cancel := e.finally.live[jobID]; cancel != nil {
		cancel(errFinallyAborted)
	}
}

func (e *Engine) forgetFinally(jobID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.finally.aborted, jobID)
	delete(e.finally.requested, jobID)
}

func (e *Engine) trackFinally(jobID string, cancel context.CancelCauseFunc) (done func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.finally.live == nil {
		e.finally.live = map[string]context.CancelCauseFunc{}
	}
	e.finally.live[jobID] = cancel
	if e.finally.aborted[jobID] {
		cancel(errFinallyAborted)
	}
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		delete(e.finally.live, jobID)
		delete(e.finally.aborted, jobID)
		delete(e.finally.requested, jobID)
	}
}

// resumesFinally reports an interrupted finally block that nobody has aborted.
func (e *Engine) resumesFinally(j store.PipelineJob) bool {
	if j.Status != store.PipelineStatusRunning || j.MainStatus == "" {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.finally.aborted[j.ID]
}

func (e *Engine) finallyTimeout(want time.Duration) time.Duration {
	limit := e.cfg.FinallyTimeout
	if e.cfg.FinallyLimit != nil {
		if v := e.cfg.FinallyLimit(e.base); v > 0 {
			limit = v
		}
	}
	if want <= 0 || want > limit {
		return limit
	}
	return want
}

func (jr *jobRun) stepAt(p plannedStep) Step {
	// ref: 6b7d6be65212
	switch {
	case p.Def < 0:
		return Step{}
	case p.Finally:
		return jr.jd.Finally[p.Def]
	}
	return jr.jd.Steps[p.Def]
}

// runFinally runs the job's finally block under its own timeout, detached from
// the job's cancellation and deadline. Engine shutdown or a second cancel stop
// it. It returns why the block failed, or "", and whether it was aborted.
func (jr *jobRun) runFinally(status string) (failure string, aborted bool) {
	if len(jr.jd.Finally) == 0 {
		return "", false
	}
	actx, abort := context.WithCancelCause(WithRunID(jr.e.base, jr.run.ID))
	defer abort(nil)
	defer jr.e.trackFinally(jr.row.ID, abort)()
	ctx, cancel := context.WithTimeout(actx, jr.e.finallyTimeout(time.Duration(jr.jd.FinallyTimeout)))
	defer cancel()
	isAborted := func() bool { return errors.Is(context.Cause(actx), errFinallyAborted) }

	jr.mu.Lock()
	jr.jobStatus = status
	// notify steps read this, so a cancelled job never reports success.
	jr.failed = status != finallyStatusSuccess
	jr.mu.Unlock()

	for k, p := range jr.plan {
		if !p.Finally || jr.steps[k].Status == store.PipelineStatusSucceeded || jr.steps[k].Status == store.PipelineStatusSkipped {
			continue
		}
		bg := context.WithoutCancel(ctx)
		if jr.e.base.Err() != nil {
			return failure, false
		}
		if isAborted() {
			jr.setStep(bg, k, store.PipelineStatusCancelled, reasonFinallyAborted, nil, 0)
			continue
		}
		step := jr.stepAt(p)
		// A resumed block keeps an earlier failure instead of running the step again.
		if jr.steps[k].Status == store.PipelineStatusFailed {
			if !step.ContinueOnError {
				failure = firstNonEmpty(failure, fmt.Sprintf("finally step %q failed", p.Name))
			}
			continue
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			jr.setStep(bg, k, store.PipelineStatusSkipped, reasonFinallyTimeout, nil, 0)
			failure = firstNonEmpty(failure, reasonFinallyTimeout)
			continue
		}
		if step.If != "" {
			sc := jobScope(jr.run, jr.def, jr.row, jr.all)
			jr.addOutputScope(&sc)
			sc.Success, sc.Failure = status == finallyStatusSuccess, status == finallyStatusFailure
			run, err := EvalCondition(step.If, sc)
			if err != nil {
				jr.setStep(bg, k, store.PipelineStatusFailed, "invalid condition: "+err.Error(), nil, 0)
				failure = firstNonEmpty(failure, fmt.Sprintf("finally step %q failed: invalid condition", p.Name))
				continue
			}
			if !run {
				jr.setStep(bg, k, store.PipelineStatusSkipped, "condition not met", nil, 0)
				continue
			}
		}
		jr.runStepWithRetries(ctx, k, p, step)
		if jr.e.base.Err() != nil {
			return failure, false
		}
		if isAborted() && jr.steps[k].Status != store.PipelineStatusSucceeded {
			jr.setStep(bg, k, store.PipelineStatusCancelled, reasonFinallyAborted, nil, 0)
			continue
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && jr.steps[k].Status != store.PipelineStatusSucceeded {
			jr.setStep(bg, k, store.PipelineStatusFailed, reasonFinallyTimeout, nil, 0)
		}
		if jr.steps[k].Status == store.PipelineStatusFailed && !step.ContinueOnError {
			failure = firstNonEmpty(failure, fmt.Sprintf("finally step %q failed", p.Name))
		}
	}
	jr.persistOutputs(context.WithoutCancel(ctx))
	return failure, isAborted()
}
