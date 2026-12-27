package alerting

import (
	"context"
	"testing"
	"time"
)

// Counts restart at zero with the server, so a slow loop takes a while to show again. A held
// app makes the rule send for newcomers, so a forgotten one would be told twice.
func TestEngine_RestartDoesNotRenotifyLateReturningApp(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	db := newTestDB(t)
	rules := newFakeRuleStore(Rule{ID: DefaultCrashloopRuleID, Name: "crash loop", Kind: KindCrashloop,
		ResourceID: DefaultRuleResource, RestartCountThreshold: 3, RestartWindow: time.Hour, Enabled: true, ChannelID: "c1"})
	spy := &spyNotifier{}
	muteWeb(t, db, clock)
	var tracker *RestartTracker
	var engine *Engine
	start := func() {
		tracker = NewRestartTracker().WatchFrom(clock)
		engine = newTestEngine(rules, &fakeMetricsSource{}, &fakeLogsSource{}, tracker, spy)
		engine.clock = func() time.Time { return clock }
		engine.SetNoiseControl(NewNoiseControl(NoiseConfig{}, db, nil, nil))
	}
	loop := func(app string) {
		for range 20 {
			tracker.Observe("service:"+app, app+"-1", clock)
		}
	}
	tickAt := func(d time.Duration) {
		t.Helper()
		clock = clock.Add(d)
		if err := engine.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}

	start()
	loop("web")
	loop("api")
	loop("job")
	for range 3 {
		tickAt(time.Second)
	}
	before := len(spy.calls())
	if before != 2 {
		t.Fatalf("notices before the restart = %d, want api and job", before)
	}

	start()
	tickAt(time.Minute)
	loop("web")
	loop("api")
	tickAt(10 * time.Minute)
	tickAt(30 * time.Minute)
	loop("job")
	tickAt(time.Minute)
	tickAt(time.Minute)
	if got := len(spy.calls()); got != before {
		t.Fatalf("notices = %d, want %d: %+v", got, before, spy.calls()[before:])
	}
}
