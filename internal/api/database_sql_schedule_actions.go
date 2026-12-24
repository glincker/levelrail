package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/store"
)

// sqlSchedulePatchRequest has no statement, mode or owner on purpose: a run acts as its creator, so whoever could
// change what runs would act as that person.
type sqlSchedulePatchRequest struct {
	Name     *string `json:"name,omitempty"`
	Cron     *string `json:"cron,omitempty"`
	Timezone *string `json:"timezone,omitempty"`
}

type sqlScheduleRunRequest struct {
	// Confirm must equal the database name for a statement that changes data.
	Confirm string `json:"confirm,omitempty"`
}

// handleUpdateSQLSchedule changes the name or timing of a SQL schedule.
func (rt *Router) handleUpdateSQLSchedule(w http.ResponseWriter, r *http.Request) {
	// ref: 6755de33a7bd
	st, s, ok := rt.sqlScheduleFromPath(w, r)
	if !ok || rt.sqlScheduleNeedsPerson(w, r) || !rt.sqlScheduleCallerMayChange(w, r, s) {
		return
	}
	req, ok := decodeJSON[sqlSchedulePatchRequest](w, r, queryBodyMargin, decodeStrict(), decodeSingle(),
		decodeMessage("only name, cron and timezone can be changed; schedule a new statement to run other SQL"))
	if !ok {
		return
	}
	if req.Name == nil && req.Cron == nil && req.Timezone == nil {
		writeError(w, http.StatusBadRequest, "send at least one of name, cron and timezone")
		return
	}
	next := s
	if req.Name != nil {
		next.Name = strings.TrimSpace(*req.Name)
		if err := checkSQLScheduleName(next.Name); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.Cron != nil {
		next.Cron = *req.Cron
	}
	if req.Timezone != nil {
		if next.Timezone = strings.TrimSpace(*req.Timezone); next.Timezone == "" {
			next.Timezone = "UTC"
		}
	}
	now := time.Now()
	// Times that stay the same are not checked again: a schedule keeps the interval it was created with.
	if next.Cron != s.Cron || next.Timezone != s.Timezone {
		if err := checkSQLScheduleTiming(next.Cron, next.Timezone, now, rt.runtimeSettings.SQLScheduleLimits(r.Context()).MinInterval); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	err := st.UpdateDatabaseSQLSchedule(r.Context(), next, now)
	if errors.Is(err, store.ErrSQLScheduleExists) {
		writeError(w, http.StatusConflict, "there is already scheduled SQL with this name from the same creator on this database")
		return
	}
	if errors.Is(err, store.ErrSQLScheduleChanged) {
		writeError(w, http.StatusConflict, "this schedule was changed at the same time, so nothing was saved; load it again and repeat your change")
		return
	}
	if rt.sqlScheduleChanged(w, "api: update sql schedule failed", s, err) {
		rt.writeSQLSchedule(w, r, st, s)
	}
}

// handleRunSQLSchedule starts a SQL schedule now. It answers once the run started;
// the runs route has the outcome.
func (rt *Router) handleRunSQLSchedule(w http.ResponseWriter, r *http.Request) {
	_, s, ok := rt.sqlScheduleFromPath(w, r)
	if !ok || rt.sqlScheduleNeedsPerson(w, r) || !rt.sqlScheduleCallerMayChange(w, r, s) {
		return
	}
	req, ok := decodeJSON[sqlScheduleRunRequest](w, r, queryBodyMargin, decodeStrict(), decodeSingle(), decodeAllowEmpty())
	if !ok {
		return
	}
	if s.Writes && req.Confirm != s.DatabaseName {
		writeError(w, http.StatusBadRequest, "confirm must equal the database name to run a statement that changes data")
		return
	}
	if !rt.sqlScheduleMayRun(w, r, s, http.StatusConflict) {
		return
	}
	pt, pid, _, err := rt.callerPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return
	}
	noteStatement(r, s.Fingerprint, s.SQL, 0)
	run, err := store.DatabaseSQLRun{}, errSQLRunnerOff
	if runner := rt.sqlRunner.Load(); runner != nil {
		run, err = runner.runNow(r.Context(), s, sqlRunBy{pt, pid})
	}
	switch {
	case err == nil:
		writeJSON(w, http.StatusAccepted, sqlRunView(run))
	case errors.Is(err, errSQLRunnerOff):
		writeError(w, http.StatusServiceUnavailable, "scheduled SQL is not running yet on this control plane, so nothing was started; try again in a minute")
	case errors.Is(err, errSQLRunnerFull):
		writeError(w, http.StatusConflict, "other scheduled statements are running, so nothing was started; try again when they are done")
	case errors.Is(err, store.ErrSQLRunBusy):
		writeError(w, http.StatusConflict, "a run of this statement is still going, so no second one was started")
	case errors.Is(err, store.ErrSQLRunInDoubt):
		writeError(w, http.StatusConflict, "the last run may or may not have changed data, so nothing was started; check the data, then resume the schedule")
	default:
		rt.sqlScheduleChanged(w, "api: run sql schedule failed", s, err)
	}
}

// sqlScheduleCallerMayChange asks for write access to the database when the statement changes data, like the route
// that created it. The route's own gate only covers reads.
func (rt *Router) sqlScheduleCallerMayChange(w http.ResponseWriter, r *http.Request, s store.DatabaseSQLSchedule) bool {
	if !s.Writes {
		return true
	}
	pt, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return false
	}
	resolver := &dbauthz.Resolver{Engine: &dbPolicyEngine{rt: rt}}
	d, err := resolver.Resolve(r.Context(), dbauthz.Caller{PrincipalType: pt, PrincipalID: pid, Abilities: abilities}, dbauthz.ResourcePrefix+s.DatabaseName, dbauthz.ActionWrite)
	if err != nil {
		rt.internalError(w, "api: check sql schedule caller failed", err, slog.String("schedule_id", s.ID))
		return false
	}
	if !d.Allowed {
		noteDenied(r)
		writeError(w, http.StatusForbidden, "this statement changes data, so it needs write access to the database")
		return false
	}
	return true
}
