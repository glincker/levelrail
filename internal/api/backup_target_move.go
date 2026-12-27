package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

type backupTargetMoveStore interface {
	PlanBackupTargetMove(ctx context.Context, from, to string) (store.BackupTargetMovePlan, error)
	MoveBackupTarget(ctx context.Context, from, to, planHash string) (store.BackupTargetMovePlan, error)
}

type moveBackupTargetRequest struct {
	To       string `json:"to"`
	DryRun   bool   `json:"dry_run"`
	PlanHash string `json:"plan_hash"`
}

type moveBackupTargetResponse struct {
	DryRun     bool   `json:"dry_run"`
	PlanHash   string `json:"plan_hash"`
	ProbeError string `json:"probe_error,omitempty"`
	store.BackupTargetMovePlan
}

// handleMoveBackupTarget moves every app backup to another backup target.
// A dry run returns the plan; applying it needs the plan hash and a destination that answers.
func (rt *Router) handleMoveBackupTarget(w http.ResponseWriter, r *http.Request) {
	// ref: e88c39b6912e
	moves, ok := rt.backupTargets.(backupTargetMoveStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "moving backup targets is not available on this control plane")
		return
	}
	var req moveBackupTargetRequest
	if !decodeReq(w, r, &req) {
		return
	}
	from := r.PathValue("id")
	if req.To == "" || req.To == from {
		writeError(w, http.StatusBadRequest, "pick a different backup target to move to")
		return
	}
	for _, id := range []string{from, req.To} {
		if _, err := rt.userBackupTarget(r.Context(), id); errors.Is(err, store.ErrBackupTargetNotFound) {
			writeError(w, http.StatusNotFound, "backup target not found")
			return
		} else if err != nil {
			rt.internalError(w, "api: move backup target: load failed", err, slog.String("id", id))
			return
		}
	}

	probeStatus, probeError := rt.probeMoveDestination(r.Context(), req.To)
	if !req.DryRun && probeError != "" {
		writeError(w, probeStatus, probeError)
		return
	}

	rt.backupTargetKeyMu.Lock()
	defer rt.backupTargetKeyMu.Unlock()
	var (
		plan store.BackupTargetMovePlan
		err  error
	)
	if req.DryRun {
		plan, err = moves.PlanBackupTargetMove(r.Context(), from, req.To)
	} else {
		plan, err = moves.MoveBackupTarget(r.Context(), from, req.To, req.PlanHash)
	}
	switch {
	case errors.Is(err, store.ErrBackupTargetMoveStale):
		writeError(w, http.StatusConflict, "the schedules changed since they were shown, review the plan again")
	case errors.Is(err, store.ErrBackupTargetNotFound):
		writeError(w, http.StatusNotFound, "backup target not found")
	case err != nil:
		rt.internalError(w, "api: move backup target failed", err, slog.String("id", from))
	default:
		writeJSON(w, http.StatusOK, moveBackupTargetResponse{
			DryRun: req.DryRun, PlanHash: plan.Hash(from, req.To), ProbeError: probeError, BackupTargetMovePlan: plan,
		})
	}
}

// probeMoveDestination returns an empty message when the destination answers.
func (rt *Router) probeMoveDestination(ctx context.Context, id string) (int, string) {
	if rt.backupTargetTester == nil {
		return http.StatusNotImplemented, "backup target testing is not configured on this control plane (no master key set)"
	}
	ctx, cancel := context.WithTimeout(ctx, backupTargetTestTimeout)
	defer cancel()
	if err := rt.backupTargetTester.TestTarget(ctx, id); err != nil {
		return http.StatusBadGateway, backupTargetTestErrorMessage(err)
	}
	return http.StatusOK, ""
}
