package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

// pipelineJobsResponse names the jobs a retry put back in the queue.
type pipelineJobsResponse struct {
	Status string   `json:"status"`
	Jobs   []string `json:"jobs,omitempty"`
}

// rerunAttemptScan bounds the deploy history read per target; a full page of newer rows counts as newer.
const rerunAttemptScan = 100

// pipelineRerunEffects is what repeating a run can change beyond the run itself.
type pipelineRerunEffects struct {
	// Known is false when something could not be read, so the rest may be incomplete.
	Known bool `json:"known"`
	// Targets are the apps the run or a pipeline it starts can deploy, promote to or roll back.
	Targets []string `json:"targets,omitempty"`
	// HiddenTargets counts the targets the caller may not see.
	HiddenTargets int `json:"hidden_targets,omitempty"`
	// Starts names the pipelines the result of the run can start, directly or through another one.
	Starts []string `json:"starts,omitempty"`
	// NewerDeployment is true when a target the caller may see was deployed by something else since the run was created.
	NewerDeployment bool `json:"newer_deployment,omitempty"`
}

// callerRerunEffects is rerunEffects limited to the apps the caller of r may see.
func (rt *Router) callerRerunEffects(r *http.Request, run store.PipelineRun, jobs []store.PipelineJob) *pipelineRerunEffects {
	access, err := rt.hubQueueAccess(r)
	if err != nil {
		rt.logger.Warn("api: rerun effects: resolve visibility failed", slog.String("run_id", run.ID), slog.String("error", err.Error()))
		return &pipelineRerunEffects{}
	}
	eff := rt.rerunEffects(r.Context(), run, jobs, access.canSee)
	return &eff
}

// rerunEffects reads the definition stored with the run, since a rerun of failed jobs uses that one, and
// the current definitions of the pipelines its result starts.
func (rt *Router) rerunEffects(ctx context.Context, run store.PipelineRun, jobs []store.PipelineJob, canSee func(app string) bool) pipelineRerunEffects {
	unknown := func(what string, err error) {
		rt.logger.Warn("api: rerun effects: "+what, slog.String("run_id", run.ID), slog.String("error", err.Error()))
	}
	def, err := pipeline.Parse([]byte(run.Definition))
	if err != nil {
		unknown("parse stored definition failed", err)
		return pipelineRerunEffects{}
	}
	eff := pipelineRerunEffects{Known: true}
	own := store.PipelineOwnerApp(run.AppName)
	targets := pipeline.DeployTargets(def, own)

	pipes, err := rt.pipelineStore.ListPipelines(ctx, run.AppName)
	if err != nil {
		unknown("list pipelines failed", err)
	}
	if i := slices.IndexFunc(pipes, func(p store.Pipeline) bool { return p.ID == run.PipelineID }); i < 0 {
		eff.Known = false
	} else {
		chain, readable := pipeline.Downstream(pipes, pipes[i])
		eff.Known = readable
		for _, c := range chain {
			eff.Starts = append(eff.Starts, c.Pipeline.Name)
			targets = append(targets, pipeline.DeployTargets(c.Def, own)...)
		}
	}

	slices.Sort(targets)
	ran := pipeline.RanDeploys(def, own, jobs)
	for _, app := range slices.Compact(targets) {
		// Runs stored before targets had to be literal may hold an expression.
		if strings.Contains(app, "${{") {
			eff.Known = false
			continue
		}
		if !canSee(app) {
			eff.HiddenTargets++
			continue
		}
		eff.Targets = append(eff.Targets, app)
		newer, err := rt.deployedByOthersSince(ctx, app, run.CreatedAt, ran)
		if err != nil {
			unknown("read deploy history failed", err)
			eff.Known = false
		}
		eff.NewerDeployment = eff.NewerDeployment || newer
	}
	return eff
}

// deployedByOthersSince reports whether app has a deploy after since that is not one of ran. Attempts carry no
// run id, so each executed step accounts for the first image deploy recorded while it ran.
func (rt *Router) deployedByOthersSince(ctx context.Context, app string, since time.Time, ran []pipeline.RanDeploy) (bool, error) {
	pager, ok := rt.deployAttempts.(deployAttemptPager)
	if !ok {
		return false, errors.New("deploy history is not available")
	}
	attempts, err := pager.ListDeployAttemptsPage(ctx, app, nil, rerunAttemptScan)
	if err != nil {
		return false, fmt.Errorf("api: rerun effects: %w", err)
	}
	if len(attempts) == rerunAttemptScan && attempts[len(attempts)-1].StartedAt.After(since) {
		return true, nil
	}
	own := slices.Clone(ran)
	for _, a := range slices.Backward(attempts) {
		if !a.StartedAt.After(since) {
			continue
		}
		switch a.Source {
		case store.DeployAttemptSourceRestart, store.DeployAttemptSourceStart, store.DeployAttemptSourceStop:
			continue // same version as before
		case store.DeployAttemptSourceImage:
			i := slices.IndexFunc(own, func(d pipeline.RanDeploy) bool {
				return d.App == app && !a.StartedAt.Before(d.Start) && !a.StartedAt.After(d.End)
			})
			if i >= 0 {
				own = slices.Delete(own, i, i+1)
				continue
			}
		}
		return true, nil
	}
	return false, nil
}

// handleRerunFailedPipelineRun handles POST .../pipeline-runs/{id}/rerun?failed=true.
func (rt *Router) handleRerunFailedPipelineRun(w http.ResponseWriter, r *http.Request) {
	if !rt.runnerReady(w) {
		return
	}
	run, ok := rt.loadOwnedPipelineRun(w, r)
	if !ok {
		return
	}
	if !rt.authorizePipelineYAML(w, r, run.Definition, run.AppName) {
		return
	}
	keys, err := rt.pipelineRunner.RerunFailed(r.Context(), run.ID)
	rt.writePipelineJobResult(w, "retrying", keys, err)
}

// handleRetryPipelineJob handles POST .../pipeline-runs/{id}/jobs/{key}/retry.
func (rt *Router) handleRetryPipelineJob(w http.ResponseWriter, r *http.Request) {
	if !rt.runnerReady(w) {
		return
	}
	run, ok := rt.loadOwnedPipelineRun(w, r)
	if !ok {
		return
	}
	if !rt.authorizePipelineYAML(w, r, run.Definition, run.AppName) {
		return
	}
	keys, err := rt.pipelineRunner.RetryJob(r.Context(), run.ID, r.PathValue("key"))
	rt.writePipelineJobResult(w, "retrying", keys, err)
}

// handleCancelPipelineJob handles POST .../pipeline-runs/{id}/jobs/{key}/cancel.
func (rt *Router) handleCancelPipelineJob(w http.ResponseWriter, r *http.Request) {
	if !rt.runnerReady(w) {
		return
	}
	run, ok := rt.loadOwnedPipelineRun(w, r)
	if !ok {
		return
	}
	err := rt.pipelineRunner.CancelJob(r.Context(), run.ID, r.PathValue("key"))
	rt.writePipelineJobResult(w, "cancelling", nil, err)
}

func (rt *Router) writePipelineJobResult(w http.ResponseWriter, status string, keys []string, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusAccepted, pipelineJobsResponse{Status: status, Jobs: keys})
	case errors.Is(err, pipeline.ErrJobNotFound), errors.Is(err, store.ErrPipelineRunNotFound):
		writeError(w, http.StatusNotFound, "pipeline job not found")
	case errors.Is(err, pipeline.ErrRunActive), errors.Is(err, pipeline.ErrRunFinished), errors.Is(err, pipeline.ErrNotRetryable), errors.Is(err, pipeline.ErrNotCancellable), errors.Is(err, pipeline.ErrRunHeld):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, pipeline.ErrRetryUnsupported):
		writeError(w, http.StatusNotImplemented, err.Error())
	default:
		rt.internalError(w, "api: pipeline job action failed", err)
	}
}
