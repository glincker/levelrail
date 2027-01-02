package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/upgraderehearsal"
)

// UpgradeRehearser rehearses a major upgrade on a throwaway copy of a database.
type UpgradeRehearser interface {
	Start(ctx context.Context, name, toVersion string) (upgraderehearsal.Result, error)
	Status(ctx context.Context, name string) (upgraderehearsal.Result, bool, error)
	Cancel(ctx context.Context, name string) (bool, error)
}

const rehearsalUnavailable = "upgrade rehearsals are not configured on this control plane (no master key set)"

// handleStartUpgradeRehearsal handles POST /api/v1/databases/{name}/upgrade-rehearsal.
// Restores the newest backup into a throwaway server, upgrades that copy and destroys it.
// AbilityRoot like the major upgrade itself. The source database is never touched.
func (rt *Router) handleStartUpgradeRehearsal(u UpgradeRehearser) http.HandlerFunc {
	// ref: a7837c534586
	return func(w http.ResponseWriter, r *http.Request) {
		if u == nil {
			writeError(w, http.StatusNotImplemented, rehearsalUnavailable)
			return
		}
		name := r.PathValue("name")
		if _, ok := rt.loadDatabaseForRunner(w, r, name, "api: upgrade rehearsal: load database failed"); !ok {
			return
		}
		var req struct {
			Version string `json:"version"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Version == "" {
			writeError(w, http.StatusBadRequest, "version is required")
			return
		}
		res, err := u.Start(r.Context(), name, req.Version)
		switch {
		case errors.Is(err, backup.ErrRehearsalBusy), errors.Is(err, backup.ErrDrillBusy), errors.Is(err, backup.ErrDrillCapacity):
			writeError(w, http.StatusConflict, err.Error())
		case err != nil:
			rt.internalError(w, "api: upgrade rehearsal: start failed", err, slog.String("name", name))
		case res.Status == upgraderehearsal.StatusRefused:
			writeJSON(w, http.StatusOK, res)
		default:
			writeJSON(w, http.StatusAccepted, res)
		}
	}
}

// handleGetUpgradeRehearsal handles GET /api/v1/databases/{name}/upgrade-rehearsal: the latest
// rehearsal since the control plane started.
func (rt *Router) handleGetUpgradeRehearsal(u UpgradeRehearser) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u == nil {
			writeError(w, http.StatusNotImplemented, rehearsalUnavailable)
			return
		}
		res, ok, err := u.Status(r.Context(), r.PathValue("name"))
		if err != nil {
			rt.internalError(w, "api: upgrade rehearsal: status failed", err, slog.String("name", r.PathValue("name")))
			return
		}
		if !ok {
			writeError(w, http.StatusNotFound, "no rehearsal of this database has run since the control plane started")
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}

// handleCancelUpgradeRehearsal handles DELETE /api/v1/databases/{name}/upgrade-rehearsal.
// Stops a running rehearsal and destroys its copy.
func (rt *Router) handleCancelUpgradeRehearsal(u UpgradeRehearser) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u == nil {
			writeError(w, http.StatusNotImplemented, rehearsalUnavailable)
			return
		}
		cancelled, err := u.Cancel(r.Context(), r.PathValue("name"))
		if err != nil {
			rt.internalError(w, "api: upgrade rehearsal: cancel failed", err, slog.String("name", r.PathValue("name")))
			return
		}
		if !cancelled {
			writeError(w, http.StatusConflict, "no rehearsal of this database is running")
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}
}
