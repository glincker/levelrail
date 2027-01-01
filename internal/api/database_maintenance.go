package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/dbadvisor"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

const maintenanceListLimit = 20

type maintenanceStore interface {
	StartMaintenanceRun(ctx context.Context, m store.MaintenanceRun) error
	FinishMaintenanceRun(ctx context.Context, id, state, message string, at time.Time) error
	GetMaintenanceRun(ctx context.Context, database, id string) (store.MaintenanceRun, error)
	ListMaintenanceRuns(ctx context.Context, database string, limit int) ([]store.MaintenanceRun, error)
}

// liveMaintenance holds the runs this process is executing, so a restart cannot leave one "running" forever.
var liveMaintenance sync.Map

type maintenanceRequest struct {
	Schema string `json:"schema"`
	Table  string `json:"table"`
	Action string `json:"action"`
	// Confirm is the table name, required for actions that lock the table.
	Confirm string `json:"confirm,omitempty"`
}

type maintenanceResource struct {
	ID         string `json:"id"`
	Schema     string `json:"schema"`
	Table      string `json:"table"`
	Action     string `json:"action"`
	State      string `json:"state"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	// Percent is set only while running and when the server reports progress.
	Percent *int `json:"percent,omitempty"`
}

func toMaintenanceResource(m store.MaintenanceRun) maintenanceResource {
	// ref: 16c15c1a2899
	out := maintenanceResource{ID: m.ID, Schema: m.Schema, Table: m.Table, Action: m.Action, State: m.State, Error: m.Error, StartedAt: m.StartedAt.UTC().Format(time.RFC3339)}
	if !m.FinishedAt.IsZero() {
		out.FinishedAt = m.FinishedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func maintenanceTag(id string) string { return "lr-maintenance-" + id }

// maintenanceTarget resolves the running Postgres container and the run store, writing the refusal itself.
func (rt *Router) maintenanceTarget(w http.ResponseWriter, r *http.Request) (dbaccess.Postgres, maintenanceStore, bool) {
	st, ok := rt.databases.(maintenanceStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "database maintenance is not available on this control plane")
		return dbaccess.Postgres{}, nil, false
	}
	pg, _, ok := rt.dbAccessTarget(w, r)
	return pg, st, ok
}

// handleStartDatabaseMaintenance starts a maintenance run on a database.
func (rt *Router) handleStartDatabaseMaintenance(w http.ResponseWriter, r *http.Request) {
	var req maintenanceRequest
	if !decodeReq(w, r, &req) {
		return
	}
	id, err := store.NewDatabaseAccessID()
	if err != nil {
		rt.internalError(w, "api: maintenance: new id failed", err)
		return
	}
	script, err := dbadvisor.MaintenanceScript(req.Action, req.Schema, req.Table, maintenanceTag(id))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if dbadvisor.MaintenanceNeedsConfirm(req.Action) && req.Confirm != req.Table {
		writeError(w, http.StatusBadRequest, "this locks the table until it finishes, set confirm to the table name")
		return
	}
	pg, st, ok := rt.maintenanceTarget(w, r)
	if !ok {
		return
	}
	run := store.MaintenanceRun{ID: id, Database: pg.Database, Schema: req.Schema, Table: req.Table, Action: req.Action, State: store.MaintenanceRunning, RequestedBy: rt.accessActor(r).name, StartedAt: time.Now()}
	rt.closeAbandonedMaintenance(r.Context(), st, run.Database)
	// Marked live before the row exists, so a concurrent list cannot call it abandoned.
	liveMaintenance.Store(id, struct{}{})
	if err := st.StartMaintenanceRun(r.Context(), run); err != nil {
		liveMaintenance.Delete(id)
		if errors.Is(err, store.ErrMaintenanceBusy) {
			writeError(w, http.StatusConflict, "a maintenance run on this table is already running")
			return
		}
		rt.internalError(w, "api: maintenance: record failed", err, slog.String("database", run.Database))
		return
	}
	ctx := context.WithoutCancel(r.Context())
	go func() {
		defer liveMaintenance.Delete(id)
		defer safego.RecoverThen("database maintenance", func() {
			rt.logPanicRowError(id, st.FinishMaintenanceRun(context.Background(), id, store.MaintenanceFailed, panicRunMessage, time.Now()))
		})
		state, message := store.MaintenanceSucceeded, ""
		if _, err := pg.RunScript(ctx, script); err != nil {
			state, message = store.MaintenanceFailed, err.Error()
		}
		if err := st.FinishMaintenanceRun(ctx, id, state, message, time.Now()); err != nil {
			rt.logger.Warn("api: maintenance: finish failed", slog.String("id", id), slog.String("error", err.Error()))
		}
	}()
	rt.auditDatabaseAccess(r, "database.maintenance", run.Database, req.Action+" "+req.Schema+"."+req.Table, http.StatusAccepted)
	writeJSON(w, http.StatusAccepted, toMaintenanceResource(run))
}

// closeAbandonedMaintenance fails runs recorded as running that this process is not executing.
func (rt *Router) closeAbandonedMaintenance(ctx context.Context, st maintenanceStore, database string) {
	runs, err := st.ListMaintenanceRuns(ctx, database, maintenanceListLimit)
	if err != nil {
		rt.logger.Warn("api: maintenance: list failed", slog.String("database", database), slog.String("error", err.Error()))
		return
	}
	for _, m := range runs {
		if _, live := liveMaintenance.Load(m.ID); m.State != store.MaintenanceRunning || live {
			continue
		}
		if err := st.FinishMaintenanceRun(ctx, m.ID, store.MaintenanceFailed, "the control plane restarted during this run", time.Now()); err != nil {
			rt.logger.Warn("api: maintenance: close failed", slog.String("id", m.ID), slog.String("error", err.Error()))
		}
	}
}

// handleListDatabaseMaintenance handles GET /api/v1/databases/{name}/maintenance.
func (rt *Router) handleListDatabaseMaintenance(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.databases.(maintenanceStore)
	if !ok {
		writeJSON(w, http.StatusOK, map[string][]maintenanceResource{"runs": {}})
		return
	}
	name := r.PathValue("name")
	rt.closeAbandonedMaintenance(r.Context(), st, name)
	runs, err := st.ListMaintenanceRuns(r.Context(), name, maintenanceListLimit)
	if err != nil {
		rt.internalError(w, "api: maintenance: list failed", err, slog.String("database", name))
		return
	}
	out := make([]maintenanceResource, 0, len(runs))
	var pg *dbaccess.Postgres
	for _, m := range runs {
		res := toMaintenanceResource(m)
		if m.State == store.MaintenanceRunning {
			if pg == nil {
				target, _, ok := rt.maintenanceTarget(w, r)
				if !ok {
					return
				}
				pg = &target
			}
			if text, err := pg.RunScript(r.Context(), dbadvisor.MaintenanceProgressScript(maintenanceTag(m.ID))); err == nil {
				if pct, found := dbadvisor.ParseProgress(text); found {
					res.Percent = &pct
				}
			}
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, map[string][]maintenanceResource{"runs": out})
}

// handleCancelDatabaseMaintenance cancels a running database maintenance run.
func (rt *Router) handleCancelDatabaseMaintenance(w http.ResponseWriter, r *http.Request) {
	pg, st, ok := rt.maintenanceTarget(w, r)
	if !ok {
		return
	}
	m, err := st.GetMaintenanceRun(r.Context(), pg.Database, r.PathValue("id"))
	if errors.Is(err, store.ErrMaintenanceNotFound) {
		writeError(w, http.StatusNotFound, "maintenance run not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: maintenance: load failed", err)
		return
	}
	if m.State != store.MaintenanceRunning {
		writeError(w, http.StatusConflict, "this run has already finished")
		return
	}
	// Recorded first, so the statement's own error cannot turn a cancel into a failure.
	if err := st.FinishMaintenanceRun(r.Context(), m.ID, store.MaintenanceCancelled, "", time.Now()); err != nil {
		rt.internalError(w, "api: maintenance: cancel failed", err)
		return
	}
	if _, err := pg.RunScript(r.Context(), dbadvisor.MaintenanceCancelScript(maintenanceTag(m.ID))); err != nil {
		rt.writeDatabaseAccessError(w, "api: maintenance: cancel statement failed", pg.Database, err)
		return
	}
	m.State, m.FinishedAt = store.MaintenanceCancelled, time.Now()
	writeJSON(w, http.StatusOK, toMaintenanceResource(m))
}
