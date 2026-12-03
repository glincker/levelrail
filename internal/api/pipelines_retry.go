package api

import (
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

// pipelineJobsResponse names the jobs a retry put back in the queue.
type pipelineJobsResponse struct {
	Status string   `json:"status"`
	Jobs   []string `json:"jobs,omitempty"`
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
