package alerting

import (
	"context"
	"testing"
	"time"
)

// A planned window often includes a restart, so an alert held before it must still go out after the window.
func TestEngine_SilencedAlertStillFiringNotifiesAfterWindowAndRestart(t *testing.T) {
	for _, restart := range []bool{false, true} {
		name := "same process"
		if restart {
			name = "restarted during the window"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			clock := time.Now()
			db := newTestDB(t)
			rules := newFakeRuleStore(Rule{ID: "r1", Name: "errors", Kind: KindThreshold, ResourceID: "service:web",
				Metric: "cpu_percent", Comparator: GreaterThan, Threshold: 80, Enabled: true})
			spy := &spyNotifier{}
			start := func() *Engine {
				e := newTestEngine(rules, &fakeMetricsSource{samples: telemetrySample(95)}, nil, nil, spy)
				e.clock = func() time.Time { return clock }
				e.SetNoiseControl(NewNoiseControl(NoiseConfig{}, db, nil, nil))
				return e
			}
			if err := db.CreateSilence(ctx, Silence{ID: "sil_1", Matchers: SilenceMatcher{Kinds: []string{string(KindThreshold)}},
				StartsAt: clock.Add(-time.Minute), EndsAt: clock.Add(time.Hour), CreatedBy: "window:mw_1", CreatedAt: clock}); err != nil {
				t.Fatal(err)
			}
			engine := start()
			tick := func() {
				t.Helper()
				if err := engine.Tick(ctx); err != nil {
					t.Fatal(err)
				}
			}
			tick()
			if restart {
				engine = start()
			}
			clock = clock.Add(10 * time.Minute)
			tick()
			if n := len(spy.calls()); n != 0 {
				t.Fatalf("notified %d times during the window, want 0", n)
			}
			if _, err := db.ExpireSilence(ctx, "sil_1", clock); err != nil {
				t.Fatal(err)
			}
			clock = clock.Add(time.Minute)
			tick()
			tick()
			if calls := spy.calls(); len(calls) != 1 || calls[0].Resolved {
				t.Fatalf("after the window = %+v, want exactly one firing notice", calls)
			}
		})
	}
}
