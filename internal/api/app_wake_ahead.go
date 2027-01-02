package api

import (
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/wakeahead"
)

// Statuses of a wake ahead report.
const (
	wakeAheadNotEnoughHistory = "not_enough_history"
	wakeAheadNoPattern        = "no_pattern"
	wakeAheadPattern          = "pattern"
)

// wakeAheadEventLimit is the most history rows the store hands out per read.
const wakeAheadEventLimit = 1000

type wakeAheadWindow struct {
	Repeat string    `json:"repeat"`
	WakeAt time.Time `json:"wake_at"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	// Hits of Periods recorded days or weeks had a visit in this window.
	Hits    int `json:"hits"`
	Periods int `json:"periods"`
}

type wakeAheadResource struct {
	Status   string `json:"status"`
	Message  string `json:"message"`
	Timezone string `json:"timezone"`
	// HistoryFrom is the oldest recorded event, absent with no history.
	HistoryFrom  *time.Time        `json:"history_from,omitempty"`
	RecordedDays int               `json:"recorded_days"`
	NeededDays   int               `json:"needed_days"`
	Visits       int               `json:"visits"`
	Windows      []wakeAheadWindow `json:"windows"`
	// EarlyWakes are the wakes made ahead of a visit, oldest first.
	EarlyWakes []wakeAheadWake `json:"early_wakes,omitempty"`
	// Proof is this app's record; FleetProof covers every app the caller can read.
	Proof      *wakeAheadProof `json:"proof,omitempty"`
	FleetProof *wakeAheadProof `json:"fleet_proof,omitempty"`
}

// wakeAheadProof counts finished early wakes. A hit found the app ready; a miss
// had no visit, or a visitor who still waited.
type wakeAheadProof struct {
	Hits              int `json:"hits"`
	Misses            int `json:"misses"`
	ColdStartsAvoided int `json:"cold_starts_avoided"`
	// MeasuredHits of the avoided cold starts have a recorded start time;
	// WaitSavedMs is their sum, absent when none has.
	MeasuredHits int    `json:"measured_hits"`
	WaitSavedMs  *int64 `json:"wait_saved_ms,omitempty"`
}

func (p *wakeAheadProof) add(o store.WakeAheadOutcome) {
	// ref: f1c8704ed4aa
	switch o.Result {
	case wakeahead.ResultHit:
		p.Hits++
		p.ColdStartsAvoided++
		if o.WakeLatencyMs == nil {
			return
		}
		p.MeasuredHits++
		if p.WaitSavedMs == nil {
			p.WaitSavedMs = new(int64)
		}
		*p.WaitSavedMs += *o.WakeLatencyMs
	case wakeahead.ResultEarly, wakeahead.ResultUnused:
		p.Misses++
	}
}

// wakeAheadProofs returns name's proof and the one over the apps r may read.
func (rt *Router) wakeAheadProofs(r *http.Request, name string, outcomes []store.WakeAheadOutcome) (app, fleet *wakeAheadProof) {
	names := make([]string, 0, len(outcomes))
	for _, o := range outcomes {
		names = append(names, o.ServiceName)
	}
	slices.Sort(names)
	visible := rt.visibleApps(r, slices.Compact(names))
	app, fleet = &wakeAheadProof{}, &wakeAheadProof{}
	for _, o := range outcomes {
		if o.ServiceName == name {
			app.add(o)
		}
		if slices.Contains(visible, o.ServiceName) {
			fleet.add(o)
		}
	}
	return app, fleet
}

type wakeAheadWake struct {
	WokeAt      time.Time  `json:"woke_at"`
	WindowStart time.Time  `json:"window_start"`
	Result      string     `json:"result"`
	UsedAt      *time.Time `json:"used_at,omitempty"`
}

// handleAppWakeAhead handles GET /api/v1/apps/{name}/wake-ahead. It only
// reports; RunWakeAhead does the waking.
func (rt *Router) handleAppWakeAhead(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s := rt.sleepEvents()
	if s == nil {
		writeError(w, http.StatusNotImplemented, "sleep history is not available")
		return
	}
	events, err := s.ListSleepEvents(r.Context(), name, time.Time{}, wakeAheadEventLimit)
	if err != nil {
		rt.internalError(w, "api: wake ahead: list", err, slog.String("name", name))
		return
	}
	var wakes []store.WakeAheadWake
	if ws := rt.wakeAheadStore(); ws != nil {
		if wakes, err = ws.ListWakeAheadWakes(r.Context(), name); err != nil {
			rt.internalError(w, "api: wake ahead: list early wakes", err, slog.String("name", name))
			return
		}
	}
	out := wakeAheadReport(wakeAheadHistory(events, wakes), time.Now(), rt.wakeAheadConfig(r.Context()))
	for _, e := range wakes {
		item := wakeAheadWake{WokeAt: e.WokeAt, WindowStart: e.WindowStart, Result: e.Result}
		if !e.UsedAt.IsZero() {
			item.UsedAt = &e.UsedAt
		}
		out.EarlyWakes = append(out.EarlyWakes, item)
	}
	if ws := rt.wakeAheadStore(); ws != nil {
		outcomes, err := ws.ListWakeAheadOutcomes(r.Context())
		if err != nil {
			rt.internalError(w, "api: wake ahead: list outcomes", err, slog.String("name", name))
			return
		}
		out.Proof, out.FleetProof = rt.wakeAheadProofs(r, name, outcomes)
	}
	writeJSON(w, http.StatusOK, out)
}

func wakeAheadReport(h wakeahead.History, now time.Time, cfg wakeahead.Config) wakeAheadResource {
	loc := cfg.Location
	if loc == nil {
		loc = time.UTC
	}
	out := wakeAheadResource{Timezone: loc.String(), NeededDays: cfg.MinDays, Visits: len(h.Visits), Windows: []wakeAheadWindow{}}
	if !h.From.IsZero() {
		from := h.From.In(loc)
		out.HistoryFrom = &from
		out.RecordedDays = int(now.Sub(from) / (24 * time.Hour))
	}
	for _, p := range wakeahead.Upcoming(h, now, cfg) {
		out.Windows = append(out.Windows, wakeAheadWindow{Repeat: p.Repeat, WakeAt: p.WakeAt, Start: p.Start, End: p.End, Hits: p.Hits, Periods: p.Periods})
	}
	switch {
	case len(out.Windows) > 0:
		out.Status, out.Message = wakeAheadPattern, "visits repeat at these times"
	case out.RecordedDays < cfg.MinDays:
		out.Status, out.Message = wakeAheadNotEnoughHistory, "not enough history"
	default:
		out.Status, out.Message = wakeAheadNoPattern, "no repeating visit times in the recorded history"
	}
	return out
}
