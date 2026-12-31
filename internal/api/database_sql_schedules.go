package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

const (
	sqlScheduleNameMax   = 120
	sqlSchedulePausedBy  = "paused by hand"
	defaultSQLRunsListed = 20
)

// SQLScheduleStore is the scheduled SQL half of the console store. *store.DB satisfies it.
type SQLScheduleStore interface {
	CreateDatabaseSQLSchedule(ctx context.Context, s store.DatabaseSQLSchedule, maxPerDB int) (store.DatabaseSQLSchedule, error)
	GetDatabaseSQLSchedule(ctx context.Context, database, id string) (store.DatabaseSQLSchedule, error)
	ListDatabaseSQLSchedules(ctx context.Context, database string) ([]store.DatabaseSQLSchedule, error)
	PauseDatabaseSQLSchedule(ctx context.Context, database, id, reason string) error
	ResumeDatabaseSQLSchedule(ctx context.Context, database, id string, now time.Time) error
	DeleteDatabaseSQLSchedule(ctx context.Context, database, id string) error
	ListAllDatabaseSQLSchedules(ctx context.Context) ([]store.DatabaseSQLSchedule, error)
	UpdateDatabaseSQLSchedule(ctx context.Context, s store.DatabaseSQLSchedule, now time.Time) error
	ClaimManualDatabaseSQLRun(ctx context.Context, scheduleID string, now time.Time, keep int) (store.DatabaseSQLRun, error)
	DatabaseSQLChangeInDoubt(ctx context.Context, scheduleID string) (bool, error)
	CountDatabaseSQLRunFailures(ctx context.Context, scheduleID string, limit int) (int, error)
	ClaimDatabaseSQLRun(ctx context.Context, run store.DatabaseSQLRun, keep int) (store.DatabaseSQLRun, bool, error)
	FinishDatabaseSQLRun(ctx context.Context, run store.DatabaseSQLRun, keep int) error
	InterruptDatabaseSQLRuns(ctx context.Context, now time.Time, active []string) ([]store.InterruptedSQLRun, error)
	ListDatabaseSQLRuns(ctx context.Context, scheduleID string, limit int) ([]store.DatabaseSQLRun, error)
}

type sqlScheduleRequest struct {
	Name     string `json:"name"`
	SQL      string `json:"sql"`
	Cron     string `json:"cron"`
	Timezone string `json:"timezone,omitempty"`
	// Confirm must equal the database name on the write route.
	Confirm string `json:"confirm,omitempty"`
}

type sqlScheduleResource struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	SQL          string          `json:"sql"`
	Writes       bool            `json:"writes"`
	Cron         string          `json:"cron"`
	Timezone     string          `json:"timezone"`
	Enabled      bool            `json:"enabled"`
	PausedReason string          `json:"paused_reason,omitempty"`
	NextRunAt    *time.Time      `json:"next_run_at,omitempty"`
	LastRun      *sqlRunResource `json:"last_run,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
}

type sqlRunResource struct {
	ID     string    `json:"id"`
	DueAt  time.Time `json:"due_at"`
	Status string    `json:"status"`
	// Reason says why a run did not succeed. It never holds database text.
	Reason string `json:"reason,omitempty"`
	// RowCount is absent when the engine returned no result set, as for a plain DELETE.
	RowCount *int `json:"row_count,omitempty"`
	// Truncated means there were more rows than RowCount.
	Truncated  bool          `json:"truncated,omitempty"`
	FirstRows  *sqlRunSample `json:"first_rows,omitempty"`
	DurationMs int64         `json:"duration_ms"`
	StartedAt  time.Time     `json:"started_at"`
	FinishedAt *time.Time    `json:"finished_at,omitempty"`
}

type sqlRunSample struct {
	Columns []string    `json:"columns"`
	Rows    [][]*string `json:"rows"`
}

func (rt *Router) sqlSchedules() SQLScheduleStore {
	// ref: 3d01579d8e8b
	s, _ := rt.dbQueries.(SQLScheduleStore)
	return s
}

func sqlRunView(r store.DatabaseSQLRun) sqlRunResource {
	out := sqlRunResource{ID: r.ID, DueAt: r.DueAt, Status: r.Status, Reason: r.Reason, RowCount: r.RowCount,
		Truncated: r.Truncated, DurationMs: r.DurationMs, StartedAt: r.StartedAt}
	if !r.FinishedAt.IsZero() {
		out.FinishedAt = &r.FinishedAt
	}
	var sample sqlRunSample
	if r.Sample != "" && json.Unmarshal([]byte(r.Sample), &sample) == nil {
		out.FirstRows = &sample
	}
	return out
}

func sqlScheduleView(s store.DatabaseSQLSchedule, last []store.DatabaseSQLRun, now time.Time) sqlScheduleResource {
	out := sqlScheduleResource{ID: s.ID, Name: s.Name, SQL: secretmask.Mask(s.SQL), Writes: s.Writes, Cron: s.Cron, Timezone: s.Timezone,
		Enabled: s.Enabled, PausedReason: s.PausedReason, CreatedAt: s.CreatedAt}
	if s.Enabled {
		if sched, loc, err := parseSQLScheduleCron(s.Cron, s.Timezone); err == nil {
			if next := cronexpr.NextInLocation(sched, now, loc); !next.IsZero() {
				next = next.UTC()
				out.NextRunAt = &next
			}
		}
	}
	if len(last) > 0 {
		v := sqlRunView(last[0])
		out.LastRun = &v
	}
	return out
}

func parseSQLScheduleCron(expr, zone string) (*cronexpr.Schedule, *time.Location, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, nil, errors.New("timezone must be a name such as UTC or Europe/Berlin")
	}
	sched, err := cronexpr.Parse(expr)
	if err != nil {
		return nil, nil, errors.New("cron must be a five field cron expression, for example 0 3 * * *")
	}
	return sched, loc, nil
}

// checkSQLScheduleTiming says why a schedule cannot run at these times.
func checkSQLScheduleTiming(expr, zone string, now time.Time, shortest time.Duration) error {
	sched, loc, err := parseSQLScheduleCron(expr, zone)
	switch {
	case err != nil:
		return err
	case cronexpr.Validate(expr, loc, now) != nil:
		return errors.New("this cron expression never runs")
	case sqlScheduleTooOften(sched, loc, now, shortest):
		return errors.New("runs must be at least " + shortest.String() + " apart")
	}
	return nil
}

func checkSQLScheduleName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > sqlScheduleNameMax {
		return errors.New("name must be 1 to " + strconv.Itoa(sqlScheduleNameMax) + " characters")
	}
	return nil
}

// sqlScheduleTooOften looks at the next runs, since a cron expression can bunch runs together.
func sqlScheduleTooOften(sched *cronexpr.Schedule, loc *time.Location, now time.Time, shortest time.Duration) bool {
	const lookAhead = 100
	prev := cronexpr.NextInLocation(sched, now, loc)
	for range lookAhead {
		next := cronexpr.NextInLocation(sched, prev, loc)
		if next.IsZero() {
			return false
		}
		if next.Sub(prev) < shortest {
			return true
		}
		prev = next
	}
	return false
}

// handleListSQLSchedules lists scheduled SQL queries of a database.
// handleListSQLSchedules handles GET /api/v1/databases/{name}/sql-schedules.
func (rt *Router) handleListSQLSchedules(w http.ResponseWriter, r *http.Request) {
	st, pt, pid, admin, ok := rt.sqlScheduleCaller(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	rows, err := st.ListDatabaseSQLSchedules(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list sql schedules failed", err, slog.String("name", name))
		return
	}
	visible := rows[:0:0]
	var ids []string
	for _, s := range rows {
		if admin || (s.PrincipalType == pt && s.PrincipalID == pid) {
			visible = append(visible, s)
			ids = append(ids, s.ID)
		}
	}
	last, err := latestSQLRuns(r.Context(), st, ids)
	if err != nil {
		rt.internalError(w, "api: load last sql run failed", err, slog.String("name", name))
		return
	}
	out := make([]sqlScheduleResource, 0, len(visible))
	for _, s := range visible {
		out = append(out, sqlScheduleView(s, last[s.ID], time.Now()))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCreateSQLSchedule handles POST /api/v1/databases/{name}/sql-schedules.
func (rt *Router) handleCreateSQLSchedule(w http.ResponseWriter, r *http.Request) {
	rt.createSQLSchedule(w, r, false)
}

// handleCreateSQLWriteSchedule handles POST /api/v1/databases/{name}/sql-schedules/write.
func (rt *Router) handleCreateSQLWriteSchedule(w http.ResponseWriter, r *http.Request) {
	rt.createSQLSchedule(w, r, true)
}

func (rt *Router) createSQLSchedule(w http.ResponseWriter, r *http.Request, write bool) {
	st, pt, pid, _, ok := rt.sqlScheduleCaller(w, r)
	if !ok || rt.sqlScheduleNeedsPerson(w, r) {
		return
	}
	viewer := rt.databaseViewerLimits(r.Context())
	req, ok := decodeJSON[sqlScheduleRequest](w, r, int64(viewer.SQLBytes+queryBodyMargin))
	if !ok {
		return
	}
	name := r.PathValue("name")
	desired, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusBadRequest, "only a database this platform runs can have scheduled SQL")
		return
	}
	if err != nil {
		rt.internalError(w, "api: create sql schedule: load database failed", err, slog.String("name", name))
		return
	}
	limits := rt.runtimeSettings.SQLScheduleLimits(r.Context())
	req.Name, req.Timezone = strings.TrimSpace(req.Name), strings.TrimSpace(req.Timezone)
	if req.Timezone == "" {
		req.Timezone = "UTC"
	}
	dialect, supported := watchDialect(desired.Engine)
	nameErr, timingErr := checkSQLScheduleName(req.Name), checkSQLScheduleTiming(req.Cron, req.Timezone, time.Now(), limits.MinInterval)
	switch {
	case !supported:
		writeError(w, http.StatusBadRequest, "this engine has no SQL console, so it cannot have scheduled SQL")
		return
	case write && req.Confirm != desired.Name:
		writeError(w, http.StatusBadRequest, "confirm must equal the database name to schedule a statement that changes data")
		return
	case nameErr != nil:
		writeError(w, http.StatusBadRequest, nameErr.Error())
		return
	case len(req.SQL) > viewer.SQLBytes:
		writeError(w, http.StatusRequestEntityTooLarge, "statement is too large")
		return
	case strings.Contains(req.SQL, secretmask.Marker):
		writeError(w, http.StatusBadRequest, "this statement contains redacted text and cannot be run; type the real value")
		return
	case secretmask.Mask(req.SQL) != req.SQL:
		writeError(w, http.StatusBadRequest, "this statement contains a stored secret value; scheduled SQL is saved as text, so leave secrets out of it")
		return
	case timingErr != nil:
		writeError(w, http.StatusBadRequest, timingErr.Error())
		return
	}
	stmt, err := checkScheduledSQL(dialect, req.SQL, write)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s := store.DatabaseSQLSchedule{DatabaseName: name, Name: req.Name, PrincipalType: pt, PrincipalID: pid,
		SQL: req.SQL, Fingerprint: stmt.Fingerprint, Writes: write, Cron: req.Cron, Timezone: req.Timezone}
	// The first run applies the same check, so a schedule that could never run is refused now.
	if !rt.sqlScheduleMayRun(w, r, s, http.StatusForbidden) {
		return
	}
	noteStatement(r, stmt.Fingerprint, req.SQL, 0)
	saved, err := st.CreateDatabaseSQLSchedule(r.Context(), s, limits.MaxPerDB)
	switch {
	case errors.Is(err, store.ErrSQLScheduleExists):
		writeError(w, http.StatusConflict, "you already have scheduled SQL with this name on this database")
	case errors.Is(err, store.ErrSQLScheduleLimit):
		writeError(w, http.StatusConflict, "this database already has the most scheduled statements it may have")
	case errors.Is(err, store.ErrDatabaseNotFound):
		writeError(w, http.StatusBadRequest, "only a database this platform runs can have scheduled SQL")
	case err != nil:
		rt.internalError(w, "api: create sql schedule failed", err, slog.String("name", name))
	default:
		writeJSON(w, http.StatusCreated, sqlScheduleView(saved, nil, time.Now()))
	}
}

// checkScheduledSQL applies the console's statement guard. Without write only a plain SELECT passes.
func checkScheduledSQL(d dbviewer.Dialect, sql string, write bool) (dbviewer.Statement, error) {
	if write && d == dbviewer.DialectClickHouse {
		return dbviewer.Statement{}, errors.New("ClickHouse is read only here, so it cannot have a statement that changes data")
	}
	// MAX_EXECUTION_TIME covers only SELECT, so a stuck change would outlive its run and could meet the next one.
	if write && d == dbviewer.DialectMySQL {
		return dbviewer.Statement{}, errors.New("MySQL cannot stop a change at a time limit, so it cannot have a scheduled statement that changes data; reads can be scheduled")
	}
	st, err := dbviewer.Check(d, sql, write)
	if err != nil {
		return dbviewer.Statement{}, err
	}
	if !write && st.Kind != dbviewer.KindQuery {
		return dbviewer.Statement{}, errors.New("only a SELECT can be scheduled as a read; use the write schedule for a statement that changes data")
	}
	return st, nil
}

// handleListSQLScheduleRuns handles GET /api/v1/databases/{name}/sql-schedules/{id}/runs.
func (rt *Router) handleListSQLScheduleRuns(w http.ResponseWriter, r *http.Request) {
	st, s, ok := rt.sqlScheduleFromPath(w, r)
	if !ok {
		return
	}
	limit := defaultSQLRunsListed
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = min(n, rt.runtimeSettings.SQLScheduleLimits(r.Context()).RunsKept+1)
	}
	rows, err := st.ListDatabaseSQLRuns(r.Context(), s.ID, limit)
	if err != nil {
		rt.internalError(w, "api: list sql runs failed", err, slog.String("schedule_id", s.ID))
		return
	}
	out := make([]sqlRunResource, len(rows))
	for i, row := range rows {
		out[i] = sqlRunView(row)
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePauseSQLSchedule handles POST /api/v1/databases/{name}/sql-schedules/{id}/pause.
func (rt *Router) handlePauseSQLSchedule(w http.ResponseWriter, r *http.Request) {
	if st, s, ok := rt.sqlScheduleFromPath(w, r); ok {
		if s.Enabled {
			if err := st.PauseDatabaseSQLSchedule(r.Context(), s.DatabaseName, s.ID, sqlSchedulePausedBy); !rt.sqlScheduleChanged(w, "api: pause sql schedule failed", s, err) {
				return
			}
		}
		rt.writeSQLSchedule(w, r, st, s)
	}
}

// handleResumeSQLSchedule handles POST /api/v1/databases/{name}/sql-schedules/{id}/resume.
func (rt *Router) handleResumeSQLSchedule(w http.ResponseWriter, r *http.Request) {
	st, s, ok := rt.sqlScheduleFromPath(w, r)
	if !ok || rt.sqlScheduleNeedsPerson(w, r) || !rt.sqlScheduleMayRun(w, r, s, http.StatusConflict) {
		return
	}
	if err := st.ResumeDatabaseSQLSchedule(r.Context(), s.DatabaseName, s.ID, time.Now()); !rt.sqlScheduleChanged(w, "api: resume sql schedule failed", s, err) {
		return
	}
	rt.writeSQLSchedule(w, r, st, s)
}

// handleDeleteSQLSchedule handles DELETE /api/v1/databases/{name}/sql-schedules/{id}.
func (rt *Router) handleDeleteSQLSchedule(w http.ResponseWriter, r *http.Request) {
	st, s, ok := rt.sqlScheduleFromPath(w, r)
	if !ok {
		return
	}
	if err := st.DeleteDatabaseSQLSchedule(r.Context(), s.DatabaseName, s.ID); !rt.sqlScheduleChanged(w, "api: delete sql schedule failed", s, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) sqlScheduleChanged(w http.ResponseWriter, logContext string, s store.DatabaseSQLSchedule, err error) bool {
	if errors.Is(err, store.ErrSQLScheduleNotFound) {
		writeError(w, http.StatusNotFound, "scheduled SQL not found")
		return false
	}
	if err != nil {
		rt.internalError(w, logContext, err, slog.String("schedule_id", s.ID))
		return false
	}
	return true
}

func (rt *Router) writeSQLSchedule(w http.ResponseWriter, r *http.Request, st SQLScheduleStore, s store.DatabaseSQLSchedule) {
	s, err := st.GetDatabaseSQLSchedule(r.Context(), s.DatabaseName, s.ID)
	if !rt.sqlScheduleChanged(w, "api: load sql schedule failed", s, err) {
		return
	}
	last, err := st.ListDatabaseSQLRuns(r.Context(), s.ID, 1)
	if err != nil {
		rt.internalError(w, "api: load last sql run failed", err, slog.String("schedule_id", s.ID))
		return
	}
	writeJSON(w, http.StatusOK, sqlScheduleView(s, last, time.Now()))
}

// sqlScheduleNeedsPerson refuses agents and session links: a schedule outlives the request, so they cannot leave one running.
func (rt *Router) sqlScheduleNeedsPerson(w http.ResponseWriter, r *http.Request) bool {
	if _, pinned := rt.currentPinnedSession(r); pinned || rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "scheduled SQL must be created, changed, run or resumed by a person or a regular API token")
		return true
	}
	return false
}

func (rt *Router) sqlScheduleCaller(w http.ResponseWriter, r *http.Request) (st SQLScheduleStore, pt, pid string, admin, ok bool) {
	pt, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return nil, "", "", false, false
	}
	if st = rt.sqlSchedules(); st == nil {
		writeError(w, http.StatusNotImplemented, "scheduled SQL is not available on this control plane")
		return nil, "", "", false, false
	}
	return st, pt, pid, hasAbility(abilities, AbilityRoot), true
}

// sqlScheduleFromPath loads the schedule for its creator or an administrator; anyone else gets the same 404 as for a missing one.
func (rt *Router) sqlScheduleFromPath(w http.ResponseWriter, r *http.Request) (SQLScheduleStore, store.DatabaseSQLSchedule, bool) {
	st, pt, pid, admin, ok := rt.sqlScheduleCaller(w, r)
	if !ok {
		return nil, store.DatabaseSQLSchedule{}, false
	}
	s, err := st.GetDatabaseSQLSchedule(r.Context(), r.PathValue("name"), r.PathValue("id"))
	if err == nil && !admin && (s.PrincipalType != pt || s.PrincipalID != pid) {
		err = store.ErrSQLScheduleNotFound
	}
	if !rt.sqlScheduleChanged(w, "api: load sql schedule failed", s, err) {
		return nil, store.DatabaseSQLSchedule{}, false
	}
	return st, s, true
}

// sqlScheduleMayRun answers with refused when the schedule's creator could not run it.
func (rt *Router) sqlScheduleMayRun(w http.ResponseWriter, r *http.Request, s store.DatabaseSQLSchedule, refused int) bool {
	err := rt.sqlScheduleRefusal(r.Context(), s)
	var no creatorRefusal
	switch {
	case err == nil:
		return true
	case errors.As(err, &no):
		writeError(w, refused, "this statement cannot run on a schedule: "+no.Error())
	default:
		rt.internalError(w, "api: check sql schedule creator failed", err, slog.String("name", s.DatabaseName))
	}
	return false
}
