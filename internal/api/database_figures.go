package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/dbstats"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	// dbFigureMinFresh and dbFigureMinCacheWindow are floors; both widen with the live sample interval.
	dbFigureMinFresh       = 5 * time.Minute
	dbFigureMinCacheWindow = 15 * time.Minute
	// dbFigureStaleHorizon bounds how long a silent database counts as unknown rather than never sampled.
	dbFigureStaleHorizon = 24 * time.Hour
)

// Availability values of the database health figures.
const (
	figuresMeasured    = "measured"
	figuresUnknown     = "unknown"
	figuresSuspended   = "suspended"
	figuresUnsupported = "unsupported"
)

type databaseFigureSet struct {
	connUsed, connMax     float64
	cacheHits, cacheReads float64
	cacheWindow           time.Duration
	longQueries           float64
	longKnown             bool
	sampledAt             time.Time
	stale                 bool
	// last holds the figures as of the newest sample of a stale database.
	last *databaseFigureSet
}

func (rt *Router) dbStatsSeconds(ctx context.Context, key string) time.Duration {
	// ref: 3f5a6bba0b69
	if rt.runtimeSettings == nil {
		return 0
	}
	return time.Duration(rt.runtimeSettings.Limit(ctx, key)) * time.Second
}

func (rt *Router) recentSamples(ctx context.Context, res, metric string, from, to time.Time) []telemetry.Sample {
	samples, err := rt.telemetry.QueryMetrics(ctx, res, metric, from, to)
	if err != nil {
		rt.logger.Warn("api: database figures: query metrics", slog.String("metric", metric), slog.String("error", err.Error()))
		return nil
	}
	return samples
}

// databaseFigures reads the newest sampled figures. Anything not freshly measured stays unknown, never zero as healthy.
func (rt *Router) databaseFigures(ctx context.Context, d store.DesiredDatabase, now time.Time) databaseFigureSet {
	fresh := max(dbFigureMinFresh, 3*rt.dbStatsSeconds(ctx, runtimesettings.KeyDatabaseStatsInterval))
	f := databaseFigureSet{cacheWindow: max(dbFigureMinCacheWindow, fresh)}
	if rt.telemetry == nil || d.Suspended {
		return f
	}
	res := dbstats.ResourceID(d.Name)
	if rt.readDatabaseFigures(ctx, res, &f, fresh, now) || d.Engine != store.EnginePostgres {
		return f
	}
	if at, ok := rt.newestSampleAt(ctx, res, telemetry.MetricDBConnMax); ok && now.Sub(at) <= dbFigureStaleHorizon {
		f.stale = true
		last := databaseFigureSet{cacheWindow: f.cacheWindow}
		if rt.readDatabaseFigures(ctx, res, &last, fresh, at) {
			f.last = &last
		}
	}
	return f
}

func (rt *Router) newestSampleAt(ctx context.Context, res, metric string) (time.Time, bool) {
	samples, err := rt.telemetry.LatestByMetric(ctx, metric)
	if err != nil {
		rt.logger.Warn("api: database figures: latest samples", slog.String("metric", metric), slog.String("error", err.Error()))
	}
	for _, s := range samples {
		if s.ResourceID == res {
			return s.Timestamp, true
		}
	}
	return time.Time{}, false
}

// readDatabaseFigures fills f from the samples ending at the given time, false when there is no connection limit.
func (rt *Router) readDatabaseFigures(ctx context.Context, res string, f *databaseFigureSet, fresh time.Duration, at time.Time) bool {
	latest := func(metric string) (telemetry.Sample, bool) {
		s := rt.recentSamples(ctx, res, metric, at.Add(-fresh), at)
		if len(s) == 0 {
			return telemetry.Sample{}, false
		}
		return s[len(s)-1], true
	}
	limit, ok := latest(telemetry.MetricDBConnMax)
	if !ok {
		return false
	}
	f.connMax, f.sampledAt = limit.Value, limit.Timestamp
	if s, ok := latest(telemetry.MetricDBConnTotal); ok {
		f.connUsed = s.Value
	}
	if s, ok := latest(telemetry.MetricDBLongQueries); ok {
		f.longQueries, f.longKnown = s.Value, true
	}
	sum := func(metric string) (total float64) {
		for _, s := range rt.recentSamples(ctx, res, metric, at.Add(-f.cacheWindow), at) {
			total += s.Value
		}
		return total
	}
	f.cacheHits, f.cacheReads = sum(telemetry.MetricDBBlksHit), sum(telemetry.MetricDBBlksRead)
	return true
}

type databaseHealthFiguresResponse struct {
	Database           string     `json:"database"`
	Engine             string     `json:"engine"`
	Availability       string     `json:"availability"`
	SampledAt          *time.Time `json:"sampled_at,omitempty"`
	ConnectionsUsed    *float64   `json:"connections_used,omitempty"`
	ConnectionsMax     *float64   `json:"connections_max,omitempty"`
	ConnectionsPercent *float64   `json:"connections_percent,omitempty"`
	CacheHitPercent    *float64   `json:"cache_hit_percent,omitempty"`
	CacheWindowSeconds int        `json:"cache_window_seconds"`
	LongRunningQueries *float64   `json:"long_running_queries,omitempty"`
	LongQuerySeconds   int        `json:"long_query_seconds"`
}

// handleGetDatabaseHealthFigures handles GET /api/v1/databases/{name}/health-figures.
func (rt *Router) handleGetDatabaseHealthFigures(w http.ResponseWriter, r *http.Request) {
	if rt.databases == nil || rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "database statistics are not configured")
		return
	}
	name := r.PathValue("name")
	dbs, err := rt.databases.ListDesiredDatabases(r.Context())
	if err != nil {
		rt.logger.Error("api: database health figures: list databases", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "could not read databases")
		return
	}
	for _, d := range dbs {
		if d.Name == name {
			writeJSON(w, http.StatusOK, rt.healthFiguresResponse(r.Context(), d, time.Now()))
			return
		}
	}
	writeError(w, http.StatusNotFound, "database not found")
}

func (rt *Router) healthFiguresResponse(ctx context.Context, d store.DesiredDatabase, now time.Time) databaseHealthFiguresResponse {
	f := rt.databaseFigures(ctx, d, now)
	out := databaseHealthFiguresResponse{
		Database: d.Name, Engine: d.Engine, Availability: figuresUnknown,
		CacheWindowSeconds: int(f.cacheWindow.Seconds()),
		LongQuerySeconds:   int(rt.dbStatsSeconds(ctx, runtimesettings.KeyDatabaseStatsLongQuery).Seconds()),
	}
	switch {
	case d.Engine != store.EnginePostgres:
		out.Availability = figuresUnsupported
		return out
	case d.Suspended:
		out.Availability = figuresSuspended
		return out
	case f.sampledAt.IsZero():
		return out
	}
	out.Availability, out.SampledAt = figuresMeasured, &f.sampledAt
	out.ConnectionsUsed, out.ConnectionsMax = &f.connUsed, &f.connMax
	if f.connMax > 0 {
		pct := f.connUsed / f.connMax * 100
		out.ConnectionsPercent = &pct
	}
	if blocks := f.cacheHits + f.cacheReads; blocks > 0 {
		pct := f.cacheHits / blocks * 100
		out.CacheHitPercent = &pct
	}
	if f.longKnown {
		out.LongRunningQueries = &f.longQueries
	}
	return out
}
