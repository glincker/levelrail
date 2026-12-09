package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type growthStore interface {
	ListGrowth(ctx context.Context, database string, since time.Time, maxPasses int) ([]store.GrowthPoint, error)
}

type growthPoint struct {
	At    time.Time `json:"at"`
	Bytes int64     `json:"bytes"`
}

type growthSeries struct {
	Schema string        `json:"schema"`
	Table  string        `json:"table"`
	Index  string        `json:"index,omitempty"`
	Points []growthPoint `json:"points"`
}

type databaseGrowthResponse struct {
	Database        string         `json:"database"`
	Engine          string         `json:"engine"`
	Days            int            `json:"days"`
	IntervalMinutes int            `json:"interval_minutes"`
	RetentionDays   int            `json:"retention_days"`
	Series          []growthSeries `json:"series"`
}

// handleGetDatabaseGrowth handles GET /api/v1/databases/{name}/growth?days=N: stored table and index sizes, oldest first.
func (rt *Router) handleGetDatabaseGrowth(w http.ResponseWriter, r *http.Request) {
	gs, ok := rt.databases.(growthStore)
	if !ok || rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "growth history is not configured")
		return
	}
	name := r.PathValue("name")
	d, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if err != nil {
		if errors.Is(err, store.ErrDatabaseNotFound) {
			writeError(w, http.StatusNotFound, "database not found")
			return
		}
		rt.internalError(w, "api: database growth: load database", err)
		return
	}
	switch d.Engine {
	case store.EnginePostgres, store.EngineMySQL, store.EngineMariaDB:
	default:
		writeError(w, http.StatusBadRequest, "growth history supports Postgres and MySQL only, not "+d.Engine)
		return
	}
	cfg := rt.runtimeSettings.DBGrowth(r.Context())
	retentionDays := int(cfg.Retention / (24 * time.Hour))
	days := retentionDays
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "days must be a positive whole number")
			return
		}
		days = min(n, retentionDays)
	}
	passes := int(time.Duration(days)*24*time.Hour/max(cfg.Interval, time.Minute)) + 1
	pts, err := gs.ListGrowth(r.Context(), name, time.Now().Add(-time.Duration(days)*24*time.Hour), passes)
	if err != nil {
		rt.internalError(w, "api: database growth: list", err)
		return
	}
	writeJSON(w, http.StatusOK, databaseGrowthResponse{
		Database: name, Engine: d.Engine, Days: days, IntervalMinutes: int(cfg.Interval / time.Minute),
		RetentionDays: retentionDays, Series: groupGrowth(pts),
	})
}

func groupGrowth(pts []store.GrowthPoint) []growthSeries {
	out := []growthSeries{}
	idx := map[[3]string]int{}
	for _, p := range pts {
		k := [3]string{p.Schema, p.Table, p.IndexName}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, growthSeries{Schema: p.Schema, Table: p.Table, Index: p.IndexName, Points: []growthPoint{}})
		}
		out[i].Points = append(out[i].Points, growthPoint{At: p.SampledAt, Bytes: p.SizeBytes})
	}
	return out
}
