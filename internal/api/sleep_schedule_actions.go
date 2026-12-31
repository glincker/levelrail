package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// sleepSchedulePatch carries only the fields a caller wants to change.
type sleepSchedulePatch struct {
	Name      *string   `json:"name"`
	Timezone  *string   `json:"timezone"`
	SleepCron *string   `json:"sleep_cron"`
	WakeCron  *string   `json:"wake_cron"`
	Apps      *[]string `json:"apps"`
	Databases *[]string `json:"databases"`
}

type sleepScheduleRunRequest struct {
	Action string `json:"action"`
}

type sleepScheduleRunResult struct {
	Schedule sleepScheduleResource `json:"schedule"`
	Plan     sleepBulkPlan         `json:"plan"`
}

// reachableSchedule finds a schedule the caller holds deploy on for every target, else writes 404.
func (rt *Router) reachableSchedule(w http.ResponseWriter, r *http.Request, st sleepScheduleStore) (store.SleepSchedule, bool) {
	// ref: b9c48f2f855b
	list, ok := rt.visibleSchedules(w, r, st, AbilityDeploy)
	if !ok {
		return store.SleepSchedule{}, false
	}
	id := r.PathValue("id")
	i := slices.IndexFunc(list, func(s store.SleepSchedule) bool { return s.ID == id })
	if i < 0 {
		writeError(w, http.StatusNotFound, "sleep schedule not found")
		return store.SleepSchedule{}, false
	}
	return list[i], true
}

// handleUpdateSleepSchedule handles PATCH /api/v1/sleep/schedules/{id}. The editor becomes the owner,
// because the schedule then runs with the editor's rights.
func (rt *Router) handleUpdateSleepSchedule(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.sleepSchedules(w)
	if !ok {
		return
	}
	if _, pinned := rt.currentPinnedSession(r); pinned || rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "sleep schedules must be edited by a person or a regular API token")
		return
	}
	cur, ok := rt.reachableSchedule(w, r, st)
	if !ok {
		return
	}
	var patch sleepSchedulePatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	in := sleepScheduleResource{Name: cur.Name, Timezone: cur.Timezone, SleepCron: cur.SleepCron, WakeCron: cur.WakeCron,
		Apps: cur.Apps, Databases: cur.Databases, Enabled: cur.Enabled}
	if patch.Name != nil {
		in.Name = *patch.Name
	}
	if patch.Timezone != nil {
		in.Timezone = *patch.Timezone
	}
	if patch.SleepCron != nil {
		in.SleepCron = *patch.SleepCron
	}
	if patch.WakeCron != nil {
		in.WakeCron = *patch.WakeCron
	}
	if patch.Apps != nil {
		in.Apps = *patch.Apps
	}
	if patch.Databases != nil {
		in.Databases = *patch.Databases
	}
	if bad := rt.validateSleepSchedule(r.Context(), &in); bad != "" {
		writeError(w, http.StatusBadRequest, bad)
		return
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: edit sleep schedule: caller", err)
		return
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		rt.internalError(w, "api: edit sleep schedule: caller", err)
		return
	}
	// Resetting checked_at keeps an edit from firing a run that fell due before it.
	next := cur
	next.Name, next.Timezone, next.SleepCron, next.WakeCron = in.Name, in.Timezone, in.SleepCron, in.WakeCron
	next.Apps, next.Databases = in.Apps, in.Databases
	next.PrincipalType, next.PrincipalID = principalType, principalID
	next.CheckedAt = time.Now().UTC().Format(time.RFC3339)
	if msg, err := rt.authorizeScheduleTargets(r.Context(), actor, next); err != nil {
		rt.internalError(w, "api: edit sleep schedule: authorize", err)
		return
	} else if msg != "" {
		writeError(w, http.StatusForbidden, msg)
		return
	}
	if err := st.UpdateSleepSchedule(r.Context(), next); errors.Is(err, store.ErrSleepScheduleExists) {
		writeError(w, http.StatusConflict, "you already have a sleep schedule with this name")
		return
	} else if errors.Is(err, store.ErrSleepScheduleNotFound) {
		writeError(w, http.StatusNotFound, "sleep schedule not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: edit sleep schedule", err)
		return
	}
	writeJSON(w, http.StatusOK, toSleepScheduleResource(next, time.Now()))
}

// handlePauseSleepSchedule handles POST /api/v1/sleep/schedules/{id}/pause, which stops a schedule without deleting it.
func (rt *Router) handlePauseSleepSchedule(w http.ResponseWriter, r *http.Request) {
	rt.setSleepScheduleEnabled(w, r, false)
}

// handleResumeSleepSchedule handles POST /api/v1/sleep/schedules/{id}/resume; runs missed while paused are not replayed.
func (rt *Router) handleResumeSleepSchedule(w http.ResponseWriter, r *http.Request) {
	rt.setSleepScheduleEnabled(w, r, true)
}

func (rt *Router) setSleepScheduleEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	st, ok := rt.sleepSchedules(w)
	if !ok {
		return
	}
	if rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "agents cannot pause or resume sleep schedules")
		return
	}
	cur, ok := rt.reachableSchedule(w, r, st)
	if !ok {
		return
	}
	// Resume moves checked_at to now so a long pause never replays missed runs.
	checkedAt := ""
	if enabled {
		checkedAt = time.Now().UTC().Format(time.RFC3339)
		cur.CheckedAt = checkedAt
	}
	cur.Enabled = enabled
	if err := st.SetSleepScheduleEnabled(r.Context(), cur.ID, enabled, checkedAt); errors.Is(err, store.ErrSleepScheduleNotFound) {
		writeError(w, http.StatusNotFound, "sleep schedule not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: pause or resume sleep schedule", err)
		return
	}
	writeJSON(w, http.StatusOK, toSleepScheduleResource(cur, time.Now()))
}

// handleRunSleepSchedule handles POST /api/v1/sleep/schedules/{id}/run. It runs the targets now with
// the caller's rights, each item through its single route like the bulk apply.
func (rt *Router) handleRunSleepSchedule(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.sleepSchedules(w)
	if !ok {
		return
	}
	if rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "agents cannot run sleep schedules")
		return
	}
	cur, ok := rt.reachableSchedule(w, r, st)
	if !ok {
		return
	}
	var req sleepScheduleRunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Action != sleepActionSleep && req.Action != sleepActionWake) {
		writeError(w, http.StatusBadRequest, `action must be "sleep" or "wake"`)
		return
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		rt.internalError(w, "api: run sleep schedule: caller", err)
		return
	}
	plan, err := rt.planSleepBulk(r.Context(), actor, sleepBulkRequest{Action: req.Action, Apps: cur.Apps, Databases: cur.Databases})
	if err != nil {
		rt.internalError(w, "api: run sleep schedule: plan", err)
		return
	}
	for _, it := range plan.Items {
		if it.Status == bulkDenied || it.Status == bulkNotFound {
			writeError(w, http.StatusForbidden, "you cannot "+req.Action+" "+it.Kind+" "+it.Name)
			return
		}
	}
	doer := rt.iacDoer(r)
	rt.runSleepPlan(r.Context(), &plan, func(ctx context.Context, it sleepBulkItem) error {
		_, pattern := bulkRoute(plan.Action, it.Kind)
		return doer.Do(ctx, http.MethodPost, bulkPath(pattern, it.Name), nil, nil)
	})
	cur.LastRunAt = time.Now().UTC().Format(time.RFC3339)
	cur.LastResult = sleepRunNowPrefix + sleepPlanSummary(req.Action, plan)
	if err := st.SetSleepScheduleResult(r.Context(), cur.ID, cur.LastRunAt, cur.LastResult); err != nil {
		rt.internalError(w, "api: run sleep schedule: record result", err)
		return
	}
	writeJSON(w, http.StatusOK, sleepScheduleRunResult{Schedule: toSleepScheduleResource(cur, time.Now()), Plan: plan})
}
