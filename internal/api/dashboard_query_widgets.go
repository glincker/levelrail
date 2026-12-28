package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultQueryChartTTL = time.Minute
	queryChartCacheSlots = 256
)

type queryChartResource struct {
	Name      string      `json:"name"`
	Columns   []string    `json:"columns"`
	Rows      [][]*string `json:"rows"`
	Truncated bool        `json:"truncated,omitempty"`
	RanAt     time.Time   `json:"ran_at"`
}

type queryChartEntry struct {
	res     queryChartResource
	expires time.Time
}

var queryCharts = struct {
	sync.Mutex
	m map[string]queryChartEntry
}{m: map[string]queryChartEntry{}}

func queryChartGet(key string, now time.Time) (queryChartResource, bool) {
	// ref: 738f40ca9286
	queryCharts.Lock()
	defer queryCharts.Unlock()
	e, ok := queryCharts.m[key]
	if !ok || now.After(e.expires) {
		return queryChartResource{}, false
	}
	return e.res, true
}

func queryChartPut(key string, res queryChartResource, expires, now time.Time) {
	queryCharts.Lock()
	defer queryCharts.Unlock()
	if len(queryCharts.m) >= queryChartCacheSlots {
		for k, e := range queryCharts.m {
			if now.After(e.expires) || len(queryCharts.m) >= queryChartCacheSlots {
				delete(queryCharts.m, k)
			}
		}
	}
	queryCharts.m[key] = queryChartEntry{res: res, expires: expires}
}

func (rt *Router) queryChartTTL(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return defaultQueryChartTTL
	}
	return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDatabaseChartCacheSeconds)) * time.Second
}

// handleDatabaseQueryChart handles GET /api/v1/databases/{name}/saved-queries/{id}/chart:
// the caller's own saved query, run read only, with a cached result.
func (rt *Router) handleDatabaseQueryChart(w http.ResponseWriter, r *http.Request) {
	pt, pid, ok := rt.queryOwner(w, r)
	if !ok {
		return
	}
	name, id := r.PathValue("name"), r.PathValue("id")
	saved, err := rt.dbQueries.ListDatabaseSavedQueries(r.Context(), name, pt, pid)
	if err != nil {
		rt.internalError(w, "api: query chart: load saved query failed", err, slog.String("name", name))
		return
	}
	var q *store.DatabaseSavedQuery
	for i := range saved {
		if saved[i].ID == id {
			q = &saved[i]
		}
	}
	if q == nil {
		writeError(w, http.StatusNotFound, "saved query not found: charts only run your own saved queries")
		return
	}
	// The SQL is part of the key, so an edited query never shows its old rows.
	key := name + "\x00" + pt + "\x00" + pid + "\x00" + id + "\x00" + q.SQL
	now := time.Now()
	if res, hit := queryChartGet(key, now); hit {
		writeJSON(w, http.StatusOK, res)
		return
	}
	limits := rt.runtimeSettings.SQLScheduleLimits(r.Context())
	target, stmt, status, reason := rt.sqlScheduleTarget(r.Context(), store.DatabaseSQLSchedule{DatabaseName: name, SQL: q.SQL}, limits)
	if status != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	noteStatement(r, stmt.Fingerprint, q.SQL, 0)
	var res dbviewer.Result
	res, err = target.Run(r.Context(), stmt, false)
	if err != nil {
		rt.writeViewerError(w, "api: query chart failed", name, err)
		return
	}
	noteStatement(r, stmt.Fingerprint, q.SQL, res.RowCount)
	out := queryChartResource{Name: q.Name, Columns: res.Columns, Rows: res.Rows, Truncated: res.Truncated, RanAt: now.UTC()}
	queryChartPut(key, out, now.Add(rt.queryChartTTL(r.Context())), now)
	writeJSON(w, http.StatusOK, out)
}
