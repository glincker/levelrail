package api

import (
	"context"
	"net/http"
	"slices"
	"time"
)

type restoreDurationStore interface {
	ListSucceededRestoreDurations(ctx context.Context, databaseName string) ([]time.Duration, error)
}

type restoreEstimateResponse struct {
	Database string `json:"database"`
	// Known is false when no restore of this database has succeeded; MedianSeconds is then absent.
	Known         bool   `json:"known"`
	MedianSeconds *int64 `json:"median_seconds,omitempty"`
	Samples       int    `json:"samples"`
}

// handleDatabaseRestoreEstimate returns the median time of past successful restores.
func (rt *Router) handleDatabaseRestoreEstimate(w http.ResponseWriter, r *http.Request) {
	store, ok := rt.restoreHistory.(restoreDurationStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "restore history is not configured")
		return
	}
	name := r.PathValue("name")
	if _, ok := rt.loadDatabaseForRunner(w, r, name, "api: restore estimate: load database failed"); !ok {
		return
	}
	durations, err := store.ListSucceededRestoreDurations(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: restore estimate: list failed", err)
		return
	}
	resp := restoreEstimateResponse{Database: name, Samples: len(durations)}
	if median, ok := medianDuration(durations); ok {
		seconds := int64(median.Round(time.Second) / time.Second)
		resp.Known, resp.MedianSeconds = true, &seconds
	}
	writeJSON(w, http.StatusOK, resp)
}

func medianDuration(d []time.Duration) (time.Duration, bool) {
	if len(d) == 0 {
		return 0, false
	}
	s := slices.Clone(d)
	slices.Sort(s)
	mid := len(s) / 2
	if len(s)%2 == 0 {
		return (s[mid-1] + s[mid]) / 2, true
	}
	return s[mid], true
}
