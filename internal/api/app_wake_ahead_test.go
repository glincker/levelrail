package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/wakeahead"
)

func TestWakeAheadReport(t *testing.T) {
	cfg := wakeahead.DefaultConfig()
	now := time.Date(2026, 3, 20, 6, 0, 0, 0, time.UTC)
	daily := wakeahead.History{From: now.AddDate(0, 0, -20)}
	for d := 1; d <= 14; d++ {
		daily.Visits = append(daily.Visits, now.AddDate(0, 0, -d).Add(3*time.Hour))
	}
	for _, tc := range []struct {
		name    string
		h       wakeahead.History
		status  string
		windows int
	}{
		{"nothing recorded", wakeahead.History{}, wakeAheadNotEnoughHistory, 0},
		{"two days", wakeahead.History{From: now.AddDate(0, 0, -2)}, wakeAheadNotEnoughHistory, 0},
		{"no visits", wakeahead.History{From: daily.From}, wakeAheadNoPattern, 0},
		{"every morning", daily, wakeAheadPattern, 1},
	} {
		got := wakeAheadReport(tc.h, now, cfg)
		if got.Status != tc.status || len(got.Windows) != tc.windows {
			t.Errorf("%s = %+v, want %s with %d windows", tc.name, got, tc.status, tc.windows)
		}
	}
}

func TestWakeAheadProofs(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 3, 20, 9, 0, 0, 0, time.UTC)
	add := func(app, result string, latencyMs int64) {
		t.Helper()
		id, err := db.AddSleepEvent(ctx, store.SleepEvent{ServiceName: app, Kind: store.SleepEventWoke, Reason: store.SleepReasonPredicted, At: at})
		must(err)
		if latencyMs > 0 {
			must(db.SetSleepEventLatency(ctx, id, latencyMs))
		}
		must(db.AddWakeAheadWake(ctx, store.WakeAheadWake{ServiceName: app, WokeAt: at, SleepEventID: id, Result: result}))
	}
	add("web", wakeahead.ResultHit, 3000)
	add("web", wakeahead.ResultHit, 0)
	add("web", wakeahead.ResultEarly, 2000)
	add("web", wakeahead.ResultPending, 0)
	add("api", wakeahead.ResultUnused, 1000)
	outcomes, err := db.ListWakeAheadOutcomes(ctx)
	must(err)

	var app, fleet wakeAheadProof
	for _, o := range outcomes {
		fleet.add(o)
		if o.ServiceName == "web" {
			app.add(o)
		}
	}
	if app.Hits != 2 || app.Misses != 1 || app.ColdStartsAvoided != 2 || app.MeasuredHits != 1 || app.WaitSavedMs == nil || *app.WaitSavedMs != 3000 {
		t.Errorf("app proof = %+v", app)
	}
	if fleet.Hits != 2 || fleet.Misses != 2 {
		t.Errorf("fleet proof = %+v", fleet)
	}
	// A caller who can read nothing sees no app in the fleet totals.
	_, hidden := rt.wakeAheadProofs(httptest.NewRequest(http.MethodGet, "/", nil), "web", outcomes)
	if hidden.Hits+hidden.Misses != 0 || hidden.WaitSavedMs != nil {
		t.Errorf("unauthenticated fleet proof = %+v", hidden)
	}
}
