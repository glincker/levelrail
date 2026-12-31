package api

import (
	"context"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func init() {
	tenantRoutes["GET /api/v1/sleep"] = true
}

type sleepFleetApp struct {
	Name        string `json:"name"`
	IdleMinutes int    `json:"idle_minutes"`
	Sleeping    bool   `json:"sleeping"`
	// MemoryLimitBytes is the app's configured limit, 0 when it has none.
	MemoryLimitBytes int64 `json:"memory_limit_bytes"`
	// MeasuredMemoryBytes is the use measured before it went to sleep, null when unknown or awake.
	MeasuredMemoryBytes *int64 `json:"measured_memory_bytes"`
	// Since is when it went to sleep, present only while asleep.
	Since *time.Time `json:"since,omitempty"`
	// WakeTiming is how long this app usually takes to wake; samples is 0 with no history.
	WakeTiming wakeTimingResource `json:"wake_timing"`
}

type sleepFleetResource struct {
	Enabled  int `json:"enabled"`
	Sleeping int `json:"sleeping"`
	// ReclaimedBytes sums the measured use of apps asleep right now; unmeasured apps add nothing.
	ReclaimedBytes int64 `json:"reclaimed_bytes"`
	// AsleepSeconds7d sums the last 7 days over every app with sleeping on, null when unknown.
	AsleepSeconds7d *int64          `json:"asleep_seconds_7d"`
	Apps            []sleepFleetApp `json:"apps"`
	// IdleLimits lets a client check an idle time before it creates anything.
	IdleLimits sleepIdleLimits `json:"idle_limits"`
	Page       *pageInfo       `json:"page,omitempty"`
}

// handleSleepFleet handles GET /api/v1/sleep: every app with sleeping on that
// the caller can read, and what the asleep ones are not using.
func (rt *Router) handleSleepFleet(w http.ResponseWriter, r *http.Request) {
	canRead, err := rt.scopedAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: sleep fleet: resolve caller", err)
		return
	}
	rows, err := rt.appSleep.ListAppSleep(r.Context())
	if err != nil {
		rt.internalError(w, "api: sleep fleet: list sleep settings", err)
		return
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: sleep fleet: list apps", err)
		return
	}
	canRead = rt.withoutDeployCopies(r.Context(), canRead)
	now := time.Now()
	measured, asleep7d := rt.fleetSleepStats(r.Context(), rows, canRead, now)
	out := buildSleepFleet(rows, svcs, measured, canRead)
	out.AsleepSeconds7d = asleep7d
	out.IdleLimits = currentIdleLimits()
	out.Apps, out.Page = pageWithInfo(w, r, out.Apps)
	for i := range out.Apps {
		out.Apps[i].WakeTiming = toWakeTimingResource(rt.wakeTiming(r.Context(), out.Apps[i].Name))
	}
	rt.logger.Debug("api: sleep fleet", slog.Int("enabled", out.Enabled), slog.Int("sleeping", out.Sleeping))
	writeJSON(w, http.StatusOK, out)
}

// fleetSleepStats reads the readable apps' histories in one batch; one missing app makes the total unknown.
func (rt *Router) fleetSleepStats(ctx context.Context, rows []store.AppSleep, canRead func(string) bool, now time.Time) (map[string]*int64, *int64) {
	measured := map[string]*int64{}
	s := rt.sleepEvents()
	if s == nil {
		return measured, nil
	}
	enabled := make([]store.AppSleep, 0, len(rows))
	names := make([]string, 0, len(rows))
	for _, a := range rows {
		if a.IdleMinutes <= 0 || !canRead(a.ServiceName) {
			continue
		}
		enabled = append(enabled, a)
		names = append(names, a.ServiceName)
	}
	stats := rt.overviewSleepStats(ctx, s, names, now)
	var total int64
	complete := true
	for _, a := range enabled {
		st, ok := stats[a.ServiceName]
		if !ok {
			complete = false
			continue
		}
		total += st.AsleepSeconds7d
		if a.Sleeping {
			measured[a.ServiceName] = st.LastMemoryBytes
		}
	}
	if !complete {
		return measured, nil
	}
	return measured, &total
}

func buildSleepFleet(rows []store.AppSleep, svcs []store.DesiredService, measured map[string]*int64, canRead func(string) bool) sleepFleetResource {
	limits := make(map[string]int64, len(svcs))
	for _, s := range svcs {
		if s.Resources != nil {
			limits[s.Name] = s.Resources.MemoryBytes
		}
	}
	out := sleepFleetResource{Apps: []sleepFleetApp{}}
	for _, a := range rows {
		if a.IdleMinutes <= 0 || !canRead(a.ServiceName) {
			continue
		}
		item := sleepFleetApp{Name: a.ServiceName, IdleMinutes: a.IdleMinutes, Sleeping: a.Sleeping, MemoryLimitBytes: limits[a.ServiceName]}
		out.Enabled++
		if a.Sleeping {
			since := a.Since
			item.Since = &since
			out.Sleeping++
			if v := measured[a.ServiceName]; v != nil {
				item.MeasuredMemoryBytes = v
				out.ReclaimedBytes += *v
			}
		}
		out.Apps = append(out.Apps, item)
	}
	sort.Slice(out.Apps, func(i, j int) bool {
		if out.Apps[i].Sleeping != out.Apps[j].Sleeping {
			return out.Apps[i].Sleeping
		}
		return out.Apps[i].Name < out.Apps[j].Name
	})
	return out
}

// appListSleep is the sleep state the apps list carries per row.
type appListSleep struct {
	IdleMinutes int        `json:"idle_minutes"`
	Sleeping    bool       `json:"sleeping"`
	Since       *time.Time `json:"since,omitempty"`
}

// sleepRowsForApps keeps only the rows of the listed apps so a page does not
// build entries for the whole fleet.
func sleepRowsForApps(rows []store.AppSleep, names []string) []store.AppSleep {
	want := make(map[string]struct{}, len(names))
	for _, n := range names {
		want[n] = struct{}{}
	}
	out := make([]store.AppSleep, 0, len(names))
	for _, a := range rows {
		if _, ok := want[a.ServiceName]; ok {
			out = append(out, a)
		}
	}
	return out
}

func sleepByApp(rows []store.AppSleep) map[string]appListSleep {
	m := make(map[string]appListSleep, len(rows))
	for _, a := range rows {
		if a.IdleMinutes > 0 {
			item := appListSleep{IdleMinutes: a.IdleMinutes, Sleeping: a.Sleeping}
			if a.Sleeping {
				since := a.Since
				item.Since = &since
			}
			m[a.ServiceName] = item
		}
	}
	return m
}
