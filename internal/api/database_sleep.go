package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbsleep"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secretprovider"
	"github.com/glincker/levelrail/internal/store"
)

const asleepStatusLabel = "Asleep"

const msgDatabaseBusy = "the database is busy with a sleep, wake, import or restore, retry shortly"

type databaseSleepResource struct {
	Name     string `json:"name"`
	Sleeping bool   `json:"sleeping"`
	// Since is set only while the database sleeps.
	Since *time.Time `json:"since,omitempty"`
	// Stopped means stopped by hand, which wake leaves alone.
	Stopped        bool              `json:"stopped"`
	LastWakeReason string            `json:"last_wake_reason,omitempty"`
	Eligible       bool              `json:"eligible"`
	Blockers       []dbsleep.Blocker `json:"blockers"`
}

type databaseSleepRefusal struct {
	Error    string            `json:"error"`
	Blockers []dbsleep.Blocker `json:"blockers"`
}

func (rt *Router) databaseSleep(w http.ResponseWriter, r *http.Request) (*dbsleep.Service, bool) {
	// ref: 4168f01ec2de
	s, ok := rt.databases.(dbsleep.Store)
	if !ok {
		writeError(w, http.StatusNotImplemented, "database sleep is not available")
		return nil, false
	}
	// Checked per app even with no policies: wake needs only deploy, which does not grant read.
	canSee, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: database sleep: resolve caller visibility failed", err)
		return nil, false
	}
	svc := &dbsleep.Service{Store: s, Runtime: databaseSleepRuntime(), Nudger: rt.reconcileNudger, Logger: rt.logger, MeshZone: rt.meshZone, CanSeeApp: canSee}
	if rt.secrets != nil {
		svc.Secrets = rt.secrets
	}
	return svc, true
}

func databaseSleepRuntime() dbsleep.Runtime {
	return dbsleep.Runtime{
		Hosts: func(name string) []string {
			return []string{database.ContainerName(name), database.PoolerContainerName(name)}
		},
		TryHold: func(name string) (func(), bool) { return backup.TryMarkImport(backup.DatabaseBusyKey(name)) },
		Held:    func(name string) bool { return backup.CheckNoImport(backup.DatabaseBusyKey(name)) != nil },
		ProviderRef: func(value string) bool {
			_, isRef, _ := secretprovider.ParseRef(value)
			return isRef
		},
	}
}

// handleGetDatabaseSleep handles GET /api/v1/databases/{name}/sleep.
func (rt *Router) handleGetDatabaseSleep(w http.ResponseWriter, r *http.Request) {
	if svc, ok := rt.databaseSleep(w, r); ok {
		rt.writeDatabaseSleep(w, r, svc, r.PathValue("name"))
	}
}

// handleSleepDatabaseNow handles POST /api/v1/databases/{name}/sleep/now.
func (rt *Router) handleSleepDatabaseNow(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.databaseSleep(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if _, err := svc.Sleep(r.Context(), dbsleep.Request{Name: name, Reason: store.SleepReasonManual, Actor: rt.eventActor(r)}); err != nil {
		rt.writeDatabaseSleepError(w, "api: sleep database", name, err)
		return
	}
	rt.writeDatabaseSleep(w, r, svc, name)
}

// handleWakeDatabase handles POST /api/v1/databases/{name}/sleep/wake. Waking an awake database is a no-op.
func (rt *Router) handleWakeDatabase(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.databaseSleep(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	woke, err := svc.Wake(r.Context(), dbsleep.Request{Name: name, Reason: store.SleepReasonManual, Actor: rt.eventActor(r)})
	if err != nil {
		rt.writeDatabaseSleepError(w, "api: wake database", name, err)
		return
	}
	// Waking recreates the container, so staged engine params go live with it, as on start.
	if woke {
		rt.applyStagedDatabaseParams(r, name)
	}
	rt.writeDatabaseSleep(w, r, svc, name)
}

// sleepingDatabases is databaseAsleep batched, for the list.
func (rt *Router) sleepingDatabases(ctx context.Context) (map[string]bool, error) {
	s, ok := rt.databases.(interface {
		ListSleepingDatabases(context.Context) (map[string]bool, error)
	})
	if !ok {
		return nil, nil
	}
	return s.ListSleepingDatabases(ctx)
}

// databaseAsleep reports whether a suspended database is asleep rather than stopped by hand.
func (rt *Router) databaseAsleep(ctx context.Context, name string) (bool, error) {
	s, ok := rt.databases.(dbsleep.Store)
	if !ok {
		return false, nil
	}
	mark, err := s.GetDatabaseSleep(ctx, name)
	return mark.Sleeping, err
}

func (rt *Router) writeDatabaseSleep(w http.ResponseWriter, r *http.Request, svc *dbsleep.Service, name string) {
	st, err := svc.Status(r.Context(), name)
	if err != nil {
		rt.writeDatabaseSleepError(w, "api: database sleep status", name, err)
		return
	}
	out := databaseSleepResource{Name: st.Name, Sleeping: st.Sleeping, Stopped: st.Stopped, LastWakeReason: st.LastWakeReason,
		Eligible: !st.Sleeping && len(st.Blockers) == 0, Blockers: st.Blockers}
	if st.Sleeping && !st.Since.IsZero() {
		out.Since = &st.Since
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) writeDatabaseSleepError(w http.ResponseWriter, logContext, name string, err error) {
	var blocked *dbsleep.BlockedError
	switch {
	case errors.Is(err, store.ErrDatabaseNotFound):
		writeError(w, http.StatusNotFound, "database not found")
	case errors.Is(err, store.ErrDatabaseUpgradeActive):
		writeError(w, http.StatusConflict, databaseUpgradingMessage)
	case errors.As(err, &blocked):
		writeJSON(w, http.StatusConflict, databaseSleepRefusal{Error: blocked.Error(), Blockers: blocked.Blockers})
	case errors.Is(err, dbsleep.ErrBusy):
		writeJSON(w, http.StatusConflict, databaseSleepRefusal{Error: err.Error(), Blockers: []dbsleep.Blocker{{Code: dbsleep.CodeImportRunning, Detail: err.Error()}}})
	default:
		rt.internalError(w, logContext, err, slog.String("name", name))
	}
}
