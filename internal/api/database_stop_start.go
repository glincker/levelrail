package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbsleep"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

var errCloneFilling = errors.New("a restore is still filling this database, wait for it to finish")

// handleStopDatabase handles POST /api/v1/databases/{name}/stop: sets
// Suspended, the database counterpart to handleStopApp. The body is
// optional, see stopDatabaseRequest. The reconciler (not this handler) is what actually removes the
// container, on its next pass; see
// internal/reconcile/database's own Suspended handling in Reconcile.
// Unlike delete, this keeps the desired database row (and its data
// volume) exactly as they are.
func (rt *Router) handleStopDatabase(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req stopDatabaseRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, errBadBody)
		return
	}
	release, ok := rt.holdDatabase(w, r, name)
	if !ok {
		return
	}
	defer release()
	if req != (stopDatabaseRequest{}) && rt.refuseUnlessUnused(w, r, name, req) {
		return
	}

	if err := rt.setDatabaseSuspended(r.Context(), name, true); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if errors.Is(err, errCloneFilling) {
		writeError(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		rt.logger.Error("api: stop database failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	rt.reloadAndWriteDatabase(w, r, name, "stop database")
}

// setDatabaseSuspended is a manual stop or start, serialized with sleep and wake. A start returns
// store.ErrDatabaseUpgradeActive while an upgrade is open.
func (rt *Router) setDatabaseSuspended(ctx context.Context, name string, suspended bool) error {
	defer dbsleep.Lock(name)()
	return rt.setDatabaseSuspendedLocked(ctx, name, suspended)
}

// setDatabaseSuspendedLocked is setDatabaseSuspended for a caller already holding dbsleep.Lock,
// which is not reentrant.
func (rt *Router) setDatabaseSuspendedLocked(ctx context.Context, name string, suspended bool) error {
	if backup.CloneFilling(name) {
		return errCloneFilling
	}
	if !suspended {
		return rt.databases.StartDatabaseUnlessUpgrading(ctx, name)
	}
	return rt.databases.UpdateDatabaseSuspended(ctx, name, true)
}

// holdDatabase keeps imports, restores and sleep off the database while its
// container is taken away, and refuses one an upgrade or move is rewriting.
func (rt *Router) holdDatabase(w http.ResponseWriter, r *http.Request, name string) (release func(), ok bool) {
	release, reason, err := rt.tryHoldDatabase(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: check running major upgrade failed", err, slog.String("name", name))
		return nil, false
	}
	if reason != "" {
		writeError(w, http.StatusConflict, reason)
		return nil, false
	}
	if rt.refuseWhileMoving(w, r, name) {
		release()
		return nil, false
	}
	return release, true
}

// tryHoldDatabase is holdDatabase's lock part for callers that report a busy database themselves:
// reason is set, and nothing is held, when something else is using it.
func (rt *Router) tryHoldDatabase(ctx context.Context, name string) (release func(), reason string, err error) {
	clearBusy, free := backup.TryMarkImport(backup.DatabaseBusyKey(name))
	if !free {
		return nil, msgDatabaseBusy, nil
	}
	// Point-in-time restores hold this lock, not the busy mark.
	_, unlock, lockErr := backup.LockRestore(context.WithoutCancel(ctx), databaseContainerName(name))
	if lockErr != nil {
		clearBusy()
		return nil, "a restore of this database is running: wait for it to finish", nil
	}
	release = func() {
		unlock()
		clearBusy()
	}
	running, err := rt.majorUpgradeRunning(ctx, name)
	if err != nil {
		release()
		return nil, "", err
	}
	if running {
		release()
		return nil, databaseUpgradingMessage, nil
	}
	return release, "", nil
}

const databaseUpgradingMessage = "an upgrade of this database is running: wait for it to finish"

// majorUpgradeRunning reports an open major upgrade or rollback, or an open minor or patch
// upgrade run. Each of them stops the database and rewrites its data volume.
func (rt *Router) majorUpgradeRunning(ctx context.Context, name string) (bool, error) {
	if rt.majorUpgrades == nil {
		return false, nil
	}
	upgrades, err := rt.majorUpgrades.ListMajorUpgrades(ctx, name)
	if err != nil {
		return false, fmt.Errorf("check running major upgrade: %w", err)
	}
	if slices.ContainsFunc(upgrades, func(u store.MajorUpgrade) bool { return u.Status == store.BackupStatusRunning }) {
		return true, nil
	}
	runs, err := rt.majorUpgrades.ListDBUpgradeRuns(ctx, name, 0)
	if err != nil {
		return false, fmt.Errorf("check running upgrade: %w", err)
	}
	return slices.ContainsFunc(runs, func(u store.DBUpgradeRun) bool { return !store.DBUpgradeTerminal(u.State) }), nil
}

func (rt *Router) refuseWhileUpgrading(w http.ResponseWriter, r *http.Request, name string) bool {
	running, err := rt.majorUpgradeRunning(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: check running major upgrade failed", err, slog.String("name", name))
		return true
	}
	if running {
		writeError(w, http.StatusConflict, databaseUpgradingMessage)
	}
	return running
}

// checkRebuildable fails when the reconciler could not recreate the container
// with the credentials and certificate the running one has.
func (rt *Router) checkRebuildable(ctx context.Context, d *store.DesiredDatabase) error {
	key, needed := database.PasswordSecretKey(d.Engine)
	keys := []string{database.TLSCertEnvKey, database.TLSKeyEnvKey}
	if database.SupportsRedisPassword(d.Engine) {
		keys = append(keys, database.RedisPasswordEnvKey)
	}
	if rt.secrets == nil {
		if needed {
			return errors.New("secrets are not configured, so its password cannot be read")
		}
		return nil
	}
	// A control plane namespace is never read through a database name.
	if secrets.AppNamespace(d.Name) != nil {
		return errors.New("its name is reserved, so its secrets cannot be read")
	}
	if needed {
		if v, err := rt.secrets.Resolve(ctx, d.Name, key); err != nil || v == "" {
			return errors.New("its stored password cannot be read")
		}
	}
	// Optional secrets only have to resolve when they exist.
	for _, k := range keys {
		exists, err := rt.secrets.Exists(ctx, d.Name, k)
		if err != nil {
			return errors.New("its stored secrets cannot be checked")
		}
		if !exists {
			continue
		}
		if v, err := rt.secrets.Resolve(ctx, d.Name, k); err != nil || v == "" {
			return errors.New("a stored secret of this database cannot be read")
		}
	}
	return nil
}

// handleStartDatabase starts a stopped database.
//
// handleStartDatabase handles POST /api/v1/databases/{name}/start:
// clears Suspended, letting the reconciler recreate the container on its
// next pass, against the same data volume it always used. No request
// body.
func (rt *Router) handleStartDatabase(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if backup.CloneFilling(name) {
		writeError(w, http.StatusConflict, errCloneFilling.Error())
		return
	}
	unlock := dbsleep.Lock(name)
	wasSuspended := false
	if d, err := rt.databases.GetDesiredDatabase(r.Context(), name); err == nil {
		wasSuspended = d.Suspended
	}
	err := rt.databases.StartDatabaseUnlessUpgrading(r.Context(), name)
	unlock()

	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if errors.Is(err, store.ErrDatabaseUpgradeActive) {
		writeError(w, http.StatusConflict, databaseUpgradingMessage)
		return
	} else if errors.Is(err, store.ErrDatabaseRestoreHeld) {
		writeError(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		rt.logger.Error("api: start database failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// Starting a stopped database recreates its container, so a staged set goes live with it.
	if wasSuspended {
		rt.applyStagedDatabaseParams(r, name)
	}

	rt.reloadAndWriteDatabase(w, r, name, "start database")
}

// conditionWriter records a condition outside a reconcile pass.
type conditionWriter interface {
	UpsertConditions(ctx context.Context, controllerName string, conditions []reconcile.Condition) error
}

// storeCondition is the one way handlers write a condition, redacted like those the engine stores.
func storeCondition(ctx context.Context, w conditionWriter, controllerName string, cond reconcile.Condition) error {
	return w.UpsertConditions(ctx, controllerName, reconcile.RedactConditions([]reconcile.Condition{cond}))
}

// handleRestartDatabase replaces a running database's container.
//
// handleRestartDatabase handles POST /api/v1/databases/{name}/restart: the old
// container is removed before answering, and the volumes stay.
func (rt *Router) handleRestartDatabase(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "database restart is not available on this control plane")
		return
	}
	if backup.CloneFilling(name) {
		writeError(w, http.StatusConflict, errCloneFilling.Error())
		return
	}
	release, ok := rt.holdDatabase(w, r, name)
	if !ok {
		return
	}
	defer release()
	defer dbsleep.Lock(name)()

	d, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: restart database failed", err, slog.String("name", name))
		return
	}
	if d.Suspended {
		writeError(w, http.StatusConflict, "database is stopped, so there is nothing to restart; start it first")
		return
	}
	runtime, err := rt.execRuntime(d.NodeID)
	if err != nil {
		writeError(w, http.StatusConflict, "the database's node is not reachable: "+err.Error())
		return
	}
	// A closed tab must not abandon the removal halfway.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), databaseTeardownTimeout)
	defer cancel()
	if err := rt.checkRebuildable(ctx, d); err != nil {
		writeError(w, http.StatusConflict, "not restarted, the container could not be rebuilt: "+err.Error())
		return
	}
	// Staged params change the container labels, so the reconciler replaces it
	// itself and can still roll them back.
	if !rt.applyStagedDatabaseParams(r, name) {
		if err := database.New(name, rt.databases, runtime).RemoveContainer(ctx); err != nil {
			rt.internalError(w, "api: restart database failed", err, slog.String("name", name))
			return
		}
	}
	// The stored Ready belongs to the old container, so a waiter must not see it.
	if cw, ok := rt.deploys.(conditionWriter); ok {
		if err := storeCondition(ctx, cw, databaseControllerName(name), reconcile.Condition{
			Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionUnknown, Reason: "Restarting",
		}); err != nil {
			rt.logger.Warn("api: record database restart condition failed", slog.String("name", name), slog.String("error", err.Error()))
		}
	}
	rt.reloadAndWriteDatabase(w, r, name, "restart database")
}
