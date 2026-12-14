package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// RestoreVerificationStore is optional on the store, like the other late read surfaces.
type RestoreVerificationStore interface {
	GetRestoreVerification(ctx context.Context, databaseName, restoreID string) (store.RestoreVerification, error)
}

// restoreVerificationResource is the report of one restore run. TableCount and
// RowEstimate are -1 when the engine has no probe.
type restoreVerificationResource struct {
	RestoreID     string `json:"restore_id"`
	Verdict       string `json:"verdict"`
	Reason        string `json:"reason"`
	ChecksumState string `json:"checksum_state"`
	TableCount    int64  `json:"table_count"`
	RowEstimate   int64  `json:"row_estimate"`
	DurationMS    int64  `json:"duration_ms"`
	CreatedAt     string `json:"created_at"`
}

// handleGetRestoreVerification returns the verification report of one restore run, covering checksum state, table probe, duration and verdict. AbilityRead: it only reports what an earlier restore already recorded.
// Route: GET /api/v1/databases/{name}/restores/{restoreId}/verification.
func (rt *Router) handleGetRestoreVerification(w http.ResponseWriter, r *http.Request) {
	// ref: b77487981b90
	name := r.PathValue("name")
	restoreID := r.PathValue("restoreId")

	src, ok := rt.restoreHistory.(RestoreVerificationStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "restore verification is not available")
		return
	}
	v, err := src.GetRestoreVerification(r.Context(), name, restoreID)
	if errors.Is(err, store.ErrRestoreVerificationNotFound) {
		writeError(w, http.StatusNotFound, "no verification recorded for this restore")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get restore verification failed", err, slog.String("name", name), slog.String("restore_id", restoreID))
		return
	}
	writeJSON(w, http.StatusOK, restoreVerificationResource{
		RestoreID: v.RestoreHistoryID, Verdict: v.Verdict, Reason: v.Reason, ChecksumState: v.ChecksumState,
		TableCount: v.TableCount, RowEstimate: v.RowEstimate, DurationMS: v.DurationMS, CreatedAt: v.CreatedAt,
	})
}
