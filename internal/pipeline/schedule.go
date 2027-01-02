package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// schedule starts every job whose dependencies are done, resumes jobs the
// database says are running but no goroutine owns, and settles approvals.
func (e *Engine) schedule(ctx context.Context, run store.PipelineRun, def *Definition, jobs []store.PipelineJob) error {
	st := e.cfg.Store
	now := e.cfg.Now()
	tripped, inFlight := matrixState(def, jobs)
	for i := range jobs {
		j := jobs[i]
		jd := def.Jobs[baseJobName(j.Key)]
		if jd == nil {
			return fmt.Errorf("job %q not in definition", j.Key)
		}
		switch j.Status {
		case store.PipelineStatusPending:
			ready, err := needsDone(j, jobs)
			if err != nil || !ready {
				if err != nil {
					return err
				}
				continue
			}
			base := baseJobName(j.Key)
			if by, hit := tripped[base]; hit {
				if err := st.SetPipelineJobStatus(ctx, j.ID, store.PipelineStatusSkipped, "matrix fail_fast: "+by+" failed", "", 0, nil, &now); err != nil {
					return err
				}
				continue
			}
			sc := jobScope(run, def, j, jobs)
			ok, err := EvalCondition(jd.If, sc)
			if err != nil {
				if serr := st.SetPipelineJobStatus(ctx, j.ID, store.PipelineStatusFailed, "invalid condition: "+err.Error(), "", 0, nil, &now); serr != nil {
					return serr
				}
				continue
			}
			if !ok {
				reason := "condition not met"
				if jd.If == "" {
					reason = skippedReason(j, jobs)
				}
				if err := st.SetPipelineJobStatus(ctx, j.ID, store.PipelineStatusSkipped, reason, "", 0, nil, &now); err != nil {
					return err
				}
				continue
			}
			if m := jd.Matrix; m != nil && m.MaxParallel > 0 && inFlight[base] >= m.MaxParallel {
				continue
			}
			inFlight[base]++
			e.launch(ctx, run, def, j, true)
		case store.PipelineStatusRunning:
			e.launch(ctx, run, def, j, false)
		case store.PipelineStatusWaitingApproval:
			if err := e.settleApproval(ctx, run, j); err != nil {
				return err
			}
		}
	}
	return nil
}

// matrixState reports, per matrix job, the first failed instance of a fail_fast
// matrix and how many instances are running now.
func matrixState(def *Definition, jobs []store.PipelineJob) (tripped map[string]string, inFlight map[string]int) {
	tripped, inFlight = map[string]string{}, map[string]int{}
	for _, j := range jobs {
		base := baseJobName(j.Key)
		jd := def.Jobs[base]
		if jd == nil || jd.Matrix == nil {
			continue
		}
		switch {
		case j.Status == store.PipelineStatusRunning:
			inFlight[base]++
		case j.Status == store.PipelineStatusFailed && jd.Matrix.FailFast && !jd.ContinueOnError:
			if _, seen := tripped[base]; !seen {
				tripped[base] = j.Key
			}
		}
	}
	return tripped, inFlight
}

func needsDone(j store.PipelineJob, all []store.PipelineJob) (bool, error) {
	var needs []string
	if err := json.Unmarshal([]byte(j.NeedsJSON), &needs); err != nil {
		return false, fmt.Errorf("job %q needs: %w", j.Key, err)
	}
	for _, o := range all {
		if slices.Contains(needs, baseJobName(o.Key)) && !store.IsPipelineTerminal(o.Status) {
			return false, nil
		}
	}
	return true, nil
}

// launch starts a job goroutine unless one is live, a sweep is removing its
// leftovers (a later tick retries) or the parallel cap is reached. fresh marks
// a job moving from pending to running.
func (e *Engine) launch(ctx context.Context, run store.PipelineRun, def *Definition, j store.PipelineJob, fresh bool) {
	e.mu.Lock()
	if _, live := e.active[j.ID]; live || e.reapingJobs[j.ID] || len(e.active) >= e.cfg.MaxParallelJobs {
		e.mu.Unlock()
		return
	}
	e.mu.Unlock()

	reason := "running"
	if fresh {
		placed, err := e.place(ctx, run, j, def.Jobs[baseJobName(j.Key)])
		if err != nil {
			var wait *WaitError
			if errors.As(err, &wait) {
				e.waitForNode(ctx, j, wait.Reason)
				return
			}
			e.failPlacement(ctx, j, err)
			e.Nudge()
			return
		}
		j = placed
		if j.Reason != "" {
			reason = j.Reason
		}
	}

	e.mu.Lock()
	if _, live := e.active[j.ID]; live || e.reapingJobs[j.ID] || len(e.active) >= e.cfg.MaxParallelJobs {
		e.mu.Unlock()
		return
	}
	if fresh {
		// A retried job reuses its id, so earlier cancels must not stick to it.
		delete(e.finally.requested, j.ID)
		delete(e.finally.aborted, j.ID)
	}
	jctx, cancel := context.WithCancelCause(e.base)
	e.active[j.ID] = cancel
	e.traceJob(run, j)
	e.wg.Add(1)
	e.mu.Unlock()
	e.trackNode(j.NodeID, 1)

	if fresh {
		now := e.cfg.Now()
		if err := e.cfg.Store.SetPipelineJobStatus(ctx, j.ID, store.PipelineStatusRunning, reason, j.NodeID, j.Attempt, &now, nil); err != nil {
			e.cfg.Logger.Warn("pipeline: mark job running failed", slog.String("job_id", j.ID), slog.String("error", err.Error()))
		}
	}
	go func() {
		defer func() {
			e.mu.Lock()
			delete(e.active, j.ID)
			e.mu.Unlock()
			e.trackNode(j.NodeID, -1)
			cancel(nil)
			e.wg.Done()
			e.Nudge()
		}()
		e.runJob(WithRunID(jctx, run.ID), run, def, j)
	}()
}

// settleApproval turns a decided or expired approval gate into job progress.
func (e *Engine) settleApproval(ctx context.Context, run store.PipelineRun, j store.PipelineJob) error {
	st := e.cfg.Store
	now := e.cfg.Now()
	approvals, err := st.ListPipelineApprovals(ctx, run.ID)
	if err != nil {
		return err
	}
	for _, a := range approvals {
		if a.JobID != j.ID || (a.Decision == "" && (a.ExpiresAt == nil || now.Before(*a.ExpiresAt))) {
			continue
		}
		switch a.Decision {
		case "approved":
			if err := st.SetPipelineStepStatus(ctx, j.ID, a.StepIndex, store.PipelineStatusSucceeded, "approved by "+a.DecidedBy, nil, 0, nil, &now); err != nil {
				return err
			}
			return st.SetPipelineJobStatus(ctx, j.ID, store.PipelineStatusRunning, "approved by "+a.DecidedBy, "", j.Attempt, nil, nil)
		case "rejected":
			reason := "rejected by " + a.DecidedBy
			if a.Comment != "" {
				reason += ": " + a.Comment
			}
			if err := st.SetPipelineStepStatus(ctx, j.ID, a.StepIndex, store.PipelineStatusFailed, reason, nil, 0, nil, &now); err != nil {
				return err
			}
			return st.SetPipelineJobStatus(ctx, j.ID, store.PipelineStatusFailed, reason, "", j.Attempt, nil, &now)
		default:
			if err := st.SetPipelineStepStatus(ctx, j.ID, a.StepIndex, store.PipelineStatusFailed, "approval timed out", nil, 0, nil, &now); err != nil {
				return err
			}
			return st.SetPipelineJobStatus(ctx, j.ID, store.PipelineStatusFailed, "approval timed out", "", j.Attempt, nil, &now)
		}
	}
	return nil
}

func (e *Engine) jobPrefix(runID, jobID string) string {
	return fmt.Sprintf("%s-pl-%s-%s", e.cfg.NamePrefix, shortID(runID), shortID(jobID))
}

func (e *Engine) workspaceVolume(runID, jobID string) string {
	return e.jobPrefix(runID, jobID) + "-ws"
}

func (e *Engine) artifactsVolume(runID string) string {
	return fmt.Sprintf("%s-pl-%s-art", e.cfg.NamePrefix, shortID(runID))
}

// removeJobContainers force-removes any container left from a previous
// attempt or process for this job. Best effort: it runs on paths where the
// job's outcome is already decided.
func (e *Engine) removeJobContainers(ctx context.Context, run store.PipelineRun, j store.PipelineJob) {
	ctx, cancel := docker.DetachedContext(ctx)
	defer cancel()
	rt, err := e.cfg.Runtime(j.NodeID)
	if err != nil {
		return
	}
	// Services go first so their anonymous volumes are deleted, the network last once empty.
	e.removeServiceContainers(ctx, run.ID, j.ID, j.NodeID)
	defer e.removeServiceNetwork(ctx, run.ID, j.ID, j.NodeID)
	found, err := rt.ListByPrefix(ctx, e.jobPrefix(run.ID, j.ID))
	if err != nil {
		return
	}
	for _, c := range found {
		if err := rt.Remove(ctx, c.ID, true); err != nil {
			e.cfg.Logger.Warn("pipeline: remove container failed", slog.String("container", c.Name), slog.String("error", err.Error()))
		}
	}
	if vr, ok := rt.(VolumeRemover); ok {
		_ = vr.RemoveVolume(ctx, e.workspaceVolume(run.ID, j.ID))
	}
}

// cleanupRun removes the run's artifact volume from every node it used.
func (e *Engine) cleanupRun(ctx context.Context, run store.PipelineRun, jobs []store.PipelineJob) {
	e.forgetRun(run.ID)
	seen := map[string]bool{}
	for _, j := range jobs {
		if seen[j.NodeID] {
			continue
		}
		seen[j.NodeID] = true
		rt, err := e.cfg.Runtime(j.NodeID)
		if err != nil {
			continue
		}
		if vr, ok := rt.(VolumeRemover); ok {
			_ = vr.RemoveVolume(ctx, e.artifactsVolume(run.ID))
		}
	}
}

func (e *Engine) forgetRun(runID string) {
	e.mu.Lock()
	delete(e.runJobs, runID)
	e.mu.Unlock()
}

// skippedReason names the first needed job that did not succeed.
func skippedReason(j store.PipelineJob, all []store.PipelineJob) string {
	var needs []string
	_ = json.Unmarshal([]byte(j.NeedsJSON), &needs)
	for _, o := range all {
		if slices.Contains(needs, baseJobName(o.Key)) && o.Status != store.PipelineStatusSucceeded {
			return fmt.Sprintf("needed job %s %s", o.Key, o.Status)
		}
	}
	return "a needed job did not succeed"
}
