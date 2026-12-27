package api

import (
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// ScheduledTaskCanceller is implemented by runners that can stop an in-flight run.
type ScheduledTaskCanceller interface {
	CancelRun(runID string) bool
}

// handleCancelScheduledTaskRun serves POST .../jobs/{id}/runs/{run}/cancel.
func (rt *Router) handleCancelScheduledTaskRun(w http.ResponseWriter, r *http.Request) {
	// ref: 66037a328d5a
	canceller, ok := rt.scheduledTaskRunner.(ScheduledTaskCanceller)
	if !ok {
		writeError(w, http.StatusNotImplemented, "stopping job runs is not configured on this control plane")
		return
	}
	name := r.PathValue("name")
	task, ok := rt.loadOwnedScheduledTask(w, r, name, r.PathValue("id"), "stop job run")
	if !ok || !rt.requireJobExecAccess(w, r, name) {
		return
	}
	run, err := rt.scheduledTasks.GetScheduledTaskRun(r.Context(), r.PathValue("run"))
	if errors.Is(err, store.ErrScheduledTaskRunNotFound) || (err == nil && run.TaskID != task.ID) {
		writeError(w, http.StatusNotFound, "job run not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: stop job run failed", err)
		return
	}
	if !canceller.CancelRun(run.ID) {
		writeError(w, http.StatusConflict, "this run is not in flight")
		return
	}
	rt.changes.Publish(changeScheduledTasks, name)
	w.WriteHeader(http.StatusAccepted)
}
