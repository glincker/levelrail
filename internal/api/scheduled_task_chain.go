package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// jobChainStore is the optional store surface for job chains; *store.DB has it.
type jobChainStore interface {
	ListScheduledTaskChains(ctx context.Context) (map[string]string, error)
	SetScheduledTaskChain(ctx context.Context, id, afterID string) error
}

func (rt *Router) withJobChain(ctx context.Context, res scheduledTaskResource) scheduledTaskResource {
	// ref: c9c9c5db0c5d
	cs, ok := rt.scheduledTasks.(jobChainStore)
	if !ok || res.ID == "" {
		return res
	}
	chains, err := cs.ListScheduledTaskChains(ctx)
	if err != nil || chains[res.ID] == "" {
		return res
	}
	res.AfterJob, res.NextRunAt = chains[res.ID], nil
	if up, err := rt.scheduledTasks.GetScheduledTask(ctx, res.AfterJob); err == nil {
		res.AfterJobName = up.Name
	}
	return res
}

// prepareJobChain resolves req.AfterJob (ID or name) to a job of app, rejects
// cycles before anything is written, and fills the placeholder schedule.
func (rt *Router) prepareJobChain(w http.ResponseWriter, r *http.Request, app, selfID string, req *scheduledTaskResource) bool {
	req.AfterJobName = ""
	if req.AfterJob == "" {
		return true
	}
	cs, ok := rt.scheduledTasks.(jobChainStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "job chains are not supported by this control plane")
		return false
	}
	up, err := rt.scheduledTasks.GetScheduledTask(r.Context(), req.AfterJob)
	if errors.Is(err, store.ErrScheduledTaskNotFound) {
		if byName, found := rt.findJobByName(r.Context(), app, req.AfterJob); found {
			up, err = byName, nil
		}
	}
	if err != nil && !errors.Is(err, store.ErrScheduledTaskNotFound) {
		rt.internalError(w, "api: job chain: load upstream failed", err, slog.String("name", app))
		return false
	}
	if err != nil || up.ServiceName != app || isOneShotTask(up) {
		writeError(w, http.StatusBadRequest, "after_job: no such job on this app")
		return false
	}
	chains, err := cs.ListScheduledTaskChains(r.Context())
	if err != nil {
		rt.internalError(w, "api: job chain: list failed", err, slog.String("name", app))
		return false
	}
	for cur, steps := up.ID, 0; cur != ""; cur, steps = chains[cur], steps+1 {
		if cur == selfID || steps > len(chains) {
			writeError(w, http.StatusBadRequest, "after_job: this would create a cycle")
			return false
		}
	}
	req.AfterJob = up.ID
	if strings.TrimSpace(req.Schedule) == "" {
		req.Schedule = oneShotTaskSchedule
	}
	return true
}

func (rt *Router) persistJobChain(ctx context.Context, id, prev, next string) error {
	cs, ok := rt.scheduledTasks.(jobChainStore)
	if !ok || prev == next {
		return nil
	}
	if err := cs.SetScheduledTaskChain(ctx, id, next); err != nil {
		return err
	}
	if next != "" {
		return nil
	}
	// An unchained job returns to cron from now, never backfilling the time it was chained.
	t, err := rt.scheduledTasks.GetScheduledTask(ctx, id)
	if err != nil {
		return err
	}
	off := t
	off.Enabled = false
	if err := rt.scheduledTasks.UpdateScheduledTaskConfig(ctx, off, time.Now().UTC()); err != nil {
		return err
	}
	return rt.scheduledTasks.UpdateScheduledTaskConfig(ctx, t, time.Now().UTC())
}

func writeJobChainError(rt *Router, w http.ResponseWriter, err error, id string) {
	if errors.Is(err, store.ErrScheduledTaskChainInvalid) {
		writeError(w, http.StatusBadRequest, "after_job: "+err.Error())
		return
	}
	rt.internalError(w, "api: save job chain failed", err, slog.String("id", id))
}

// refuseDeleteOfChainedUpstream keeps a delete from silently stranding followers.
func (rt *Router) refuseDeleteOfChainedUpstream(w http.ResponseWriter, r *http.Request, t store.ScheduledTask) bool {
	cs, ok := rt.scheduledTasks.(jobChainStore)
	if !ok {
		return true
	}
	chains, err := cs.ListScheduledTaskChains(r.Context())
	if err != nil {
		rt.internalError(w, "api: delete scheduled task: list chains failed", err, slog.String("id", t.ID))
		return false
	}
	for follower, after := range chains {
		if after == t.ID {
			writeError(w, http.StatusConflict, fmt.Sprintf("job %s runs after this job; unchain or delete it first", follower))
			return false
		}
	}
	return true
}

// oneOffJobID extracts the one-off job ID from its hidden task name.
func oneOffJobID(taskName string) string {
	id, ok := strings.CutPrefix(taskName, oneShotTaskNamePrefix)
	if !ok {
		return ""
	}
	return id
}

// loadJobForRuns is loadOwnedScheduledTask for the read-only history routes,
// which also serve a one-off run's hidden task, addressed by task or job ID.
func (rt *Router) loadJobForRuns(w http.ResponseWriter, r *http.Request, app, id, op string) (store.ScheduledTask, bool) {
	t, err := rt.scheduledTasks.GetScheduledTask(r.Context(), id)
	if err == nil && t.ServiceName == app && isOneShotTask(t) {
		return t, true
	}
	if errors.Is(err, store.ErrScheduledTaskNotFound) && strings.HasPrefix(id, "jb_") {
		tasks, lerr := rt.scheduledTasks.ListScheduledTasksForService(r.Context(), app)
		if lerr != nil {
			rt.internalError(w, "api: "+op+": list scheduled tasks failed", lerr, slog.String("name", app))
			return store.ScheduledTask{}, false
		}
		for _, hidden := range tasks {
			if hidden.Name == oneShotTaskNamePrefix+id && isOneShotTask(hidden) {
				return hidden, true
			}
		}
	}
	return rt.loadOwnedScheduledTask(w, r, app, id, op)
}

// oneShotSibling is another one-off job of the same app that is still running.
type oneShotSibling struct {
	ID        string    `json:"id"`
	StartedAt time.Time `json:"started_at"`
	Active    int       `json:"active"`
}

func runningOneShots(app string) []oneShotSibling {
	var out []oneShotSibling
	for _, e := range oneShotRegistry.Running(app) {
		s := e.Job.Snapshot()
		out = append(out, oneShotSibling{ID: e.ID, StartedAt: s.StartedAt, Active: s.Active})
	}
	return out
}
