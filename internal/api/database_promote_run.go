package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionDatabasePromoteRun is the audit action of a replica promotion that was carried out.
const AuditActionDatabasePromoteRun = "database.replica_promote_run"

// ErrReplicaPromoteNotImplemented is what the default driver answers until an engine driver is wired in.
var ErrReplicaPromoteNotImplemented = errors.New("replica promotion is not implemented for this engine yet")

// ReplicaPromoteDriver turns a replica into the writer on its node. It must be safe to call once per promotion.
type ReplicaPromoteDriver interface {
	PromoteReplica(ctx context.Context, p store.DatabasePromotion) error
}

type notImplementedPromoteDriver struct{}

func (notImplementedPromoteDriver) PromoteReplica(context.Context, store.DatabasePromotion) error {
	// ref: af40b3507e16
	return ErrReplicaPromoteNotImplemented
}

// databasePromoteRunStore is what carrying out a promotion needs beyond recording it.
type databasePromoteRunStore interface {
	GetDatabaseFence(ctx context.Context, name string) (*store.DatabaseFence, error)
	OpenDatabasePromotion(ctx context.Context, name string) (*store.DatabasePromotion, error)
	LatestDatabasePromotion(ctx context.Context, name string) (*store.DatabasePromotion, error)
	MoveDatabasePromotion(ctx context.Context, id, from, to, errMsg string) error
}

// WithReplicaPromoteDriver sets the engine driver that carries out promotions.
func (rt *Router) WithReplicaPromoteDriver(d ReplicaPromoteDriver) { rt.replicaPromoteDriver = d }

func (rt *Router) promoteDriver() ReplicaPromoteDriver {
	if rt.replicaPromoteDriver != nil {
		return rt.replicaPromoteDriver
	}
	return notImplementedPromoteDriver{}
}

// runDatabasePromotion moves a requested promotion through running to done or failed, rechecking the fence first.
func (rt *Router) runDatabasePromotion(ctx context.Context, ps databasePromoteRunStore, p *store.DatabasePromotion) error {
	fence, err := ps.GetDatabaseFence(ctx, p.Database)
	if err == nil && (fence == nil || fence.Epoch != p.FenceEpoch) {
		err = errors.New("the fence moved since the request was recorded, request a new promotion")
	}
	if err != nil {
		if mv := ps.MoveDatabasePromotion(ctx, p.ID, store.DatabasePromotionRequested, store.DatabasePromotionFailed, err.Error()); mv != nil {
			return mv
		}
		return err
	}
	if err := ps.MoveDatabasePromotion(ctx, p.ID, store.DatabasePromotionRequested, store.DatabasePromotionRunning, ""); err != nil {
		return err
	}
	runErr := rt.promoteDriver().PromoteReplica(ctx, *p)
	to, msg := store.DatabasePromotionDone, ""
	if runErr != nil {
		to, msg = store.DatabasePromotionFailed, runErr.Error()
	}
	if err := ps.MoveDatabasePromotion(context.WithoutCancel(ctx), p.ID, store.DatabasePromotionRunning, to, msg); err != nil {
		return err
	}
	return runErr
}

// handleRunDatabasePromotion carries out the open promotion request of a database.
func (rt *Router) handleRunDatabasePromotion(w http.ResponseWriter, r *http.Request) {
	d, _, ok := rt.databaseForCopies(w, r)
	if !ok {
		return
	}
	ps, ok := rt.databases.(databasePromoteRunStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "replica promotion is not available on this control plane")
		return
	}
	if rt.runtimeSettings == nil || !rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyDatabasePromoteExecute) {
		writeError(w, http.StatusConflict, "carrying out promotions is off, turn on the databases.promote_execute setting")
		return
	}
	open, err := ps.OpenDatabasePromotion(r.Context(), d.Name)
	if err != nil {
		rt.internalError(w, "api: run promotion: read request failed", err, slog.String("name", d.Name))
		return
	}
	if open == nil {
		writeError(w, http.StatusNotFound, "no promotion request is waiting for this database")
		return
	}
	runErr := rt.runDatabasePromotion(r.Context(), ps, open)
	latest, err := ps.LatestDatabasePromotion(r.Context(), d.Name)
	if err != nil || latest == nil {
		rt.internalError(w, "api: run promotion: read result failed", err, slog.String("name", d.Name))
		return
	}
	rt.auditOperatorEvent(r, AbilityRoot, AuditActionDatabasePromoteRun, map[string]any{
		"database": d.Name, "node_id": open.NodeID, "promotion_id": open.ID, "state": latest.State, "error": latest.Error,
	})
	status := http.StatusOK
	if runErr != nil {
		status = http.StatusConflict
	}
	writeJSON(w, status, latest)
}

// handleDatabaseReplicaStatus returns the newest promotion of a database in any state.
func (rt *Router) handleDatabaseReplicaStatus(w http.ResponseWriter, r *http.Request) {
	d, _, ok := rt.databaseForCopies(w, r)
	if !ok {
		return
	}
	ps, ok := rt.databases.(databasePromoteRunStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "replica promotion is not available on this control plane")
		return
	}
	latest, err := ps.LatestDatabasePromotion(r.Context(), d.Name)
	if err != nil {
		rt.internalError(w, "api: replica status failed", err, slog.String("name", d.Name))
		return
	}
	if latest == nil {
		writeError(w, http.StatusNotFound, "this database has no promotion request")
		return
	}
	writeJSON(w, http.StatusOK, latest)
}
