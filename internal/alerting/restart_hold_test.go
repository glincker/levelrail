package alerting

import (
	"context"
	"testing"
	"time"
)

func TestRestartHold(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	const window = 10 * time.Minute
	rules := map[string]Rule{
		"crashloop":     {ID: "r1", Kind: KindCrashloop, ResourceID: "service:web"},
		"platform wide": {ID: DefaultCrashloopRuleID, Kind: KindCrashloop, ResourceID: DefaultRuleResource},
		"oom":           {ID: "r2", Kind: KindOOMKilled, ResourceID: "service:web"},
	}
	for name, r := range rules {
		t.Run(name, func(t *testing.T) {
			since := start.Add(-time.Hour)
			r.Name, r.Enabled, r.RestartCountThreshold, r.RestartWindow = name, true, 3, window
			r.Firing, r.FiringSince, r.ChannelID = true, &since, "c1"
			store, spy, clock := newFakeRuleStore(r), &spyNotifier{}, start
			engine := newTestEngine(store, &fakeMetricsSource{}, &fakeLogsSource{}, NewRestartTracker().WatchFrom(start), spy)
			engine.clock = func() time.Time { return clock }

			tick := func(at time.Duration, wantFiring bool, wantNotices int) {
				t.Helper()
				clock = start.Add(at)
				if err := engine.Tick(context.Background()); err != nil {
					t.Fatal(err)
				}
				if got := store.rules[r.ID].Firing; got != wantFiring || len(spy.calls()) != wantNotices {
					t.Fatalf("at %s: firing=%v notices=%d", at, got, len(spy.calls()))
				}
			}
			tick(0, true, 0)
			tick(window-time.Second, true, 0)
			tick(window, false, 1)
		})
	}

	idle := Rule{Kind: KindCrashloop, ResourceID: "service:web", RestartCountThreshold: 3, RestartWindow: window}
	if got := EvaluateCrashloop(NewRestartTracker().WatchFrom(start), idle, start); got.Firing {
		t.Fatal("a rule that is not firing must not start firing")
	}
}
