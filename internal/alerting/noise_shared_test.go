package alerting

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

func muteWeb(t *testing.T, db *DB, now time.Time) {
	t.Helper()
	if err := db.CreateSilence(context.Background(), Silence{ID: "sil_web", Matchers: SilenceMatcher{Apps: []string{"web"}},
		StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
}

// One muted app must never hide another app behind the same built-in rule.
func TestEngine_SharedCrashloopStaysLoudForTheOtherApp(t *testing.T) {
	tests := []struct {
		name  string
		steps [][]string // apps that start looping before each tick
		want  []string   // apps told during the window, in order
	}{
		{"muted app first", [][]string{{"web"}, {"api"}}, []string{"api"}},
		{"loud app first", [][]string{{"api"}, {"web"}}, []string{"api"}},
		{"both at once", [][]string{{"web", "api"}}, []string{"api"}},
		{"only the muted app", [][]string{{"web"}}, nil},
	}
	for _, tt := range tests {
		for _, restart := range []bool{false, true} {
			name := tt.name
			if restart {
				name += ", restarted during the window"
			}
			t.Run(name, func(t *testing.T) {
				ctx := context.Background()
				clock := time.Now()
				db := newTestDB(t)
				muteWeb(t, db, clock)
				rules := newFakeRuleStore(Rule{ID: DefaultCrashloopRuleID, Name: "An app is crash looping", Kind: KindCrashloop, ResourceID: DefaultRuleResource,
					RestartCountThreshold: 3, RestartWindow: time.Hour, NotifyURL: "https://hooks.example.test/a", Enabled: true})
				tracker, spy := NewRestartTracker(), &spyNotifier{}
				start := func() *Engine {
					e := newTestEngine(rules, nil, &fakeLogsSource{}, tracker, spy)
					e.clock = func() time.Time { return clock }
					e.SetNoiseControl(NewNoiseControl(NoiseConfig{}, db, nil, nil))
					return e
				}
				engine := start()
				tick := func() {
					t.Helper()
					clock = clock.Add(time.Second)
					if err := engine.Tick(ctx); err != nil {
						t.Fatal(err)
					}
				}
				told := func() []string {
					var apps []string
					for _, ev := range spy.calls() {
						apps = append(apps, ev.Rule.Subject)
						if other := map[string]string{"api": "web", "web": "api"}[ev.Rule.Subject]; strings.Contains(ev.BackupMissingNotice, other) {
							t.Errorf("notice for %s names %s: %q", ev.Rule.Subject, other, ev.BackupMissingNotice)
						}
					}
					return apps
				}
				for _, apps := range tt.steps {
					for _, app := range apps {
						for i := range 4 {
							tracker.Observe("service:"+app, app+"-0123abcd", clock.Add(time.Duration(i-5)*time.Second))
						}
					}
					tick()
				}
				if restart {
					engine = start()
				}
				tick()
				if got := told(); strings.Join(got, ",") != strings.Join(tt.want, ",") {
					t.Fatalf("told during the window = %v, want %v", got, tt.want)
				}
				if _, err := db.ExpireSilence(ctx, "sil_web", clock); err != nil {
					t.Fatal(err)
				}
				tick()
				tick()
				if got, want := told(), append(tt.want, "web"); strings.Join(got, ",") != strings.Join(want, ",") {
					t.Fatalf("told after the window = %v, want %v", got, want)
				}
			})
		}
	}
}

type fixedAppHealth []UnhealthyApp

func (f fixedAppHealth) UnhealthyApps() []UnhealthyApp { return f }

func TestRoute_SharedRulesAreQuietOnlyForTheCoveredApp(t *testing.T) {
	ctx := context.Background()
	unhealthy := func(t *testing.T, apps []string) Event {
		var src fixedAppHealth
		for _, app := range apps {
			src = append(src, UnhealthyApp{Container: app + "-1", Service: app})
		}
		next, notice, err := EvaluateAppUnhealthy(ctx, src, Rule{ID: "default-app-unhealthy", Kind: KindAppUnhealthy, ResourceID: DefaultRuleResource, Enabled: true}, t0)
		if err != nil {
			t.Fatal(err)
		}
		return Event{Rule: next, BackupMissingNotice: notice}
	}
	errorRate := func(t *testing.T, apps []string) Event {
		var f batchFake
		for _, app := range apps {
			for metric, v := range map[string]float64{telemetry.MetricHTTPRequests: 100, telemetry.MetricHTTPResponses5xx: 50} {
				f.samples = append(f.samples, telemetry.Sample{ResourceID: "service:" + app, Metric: metric, Timestamp: t0.Add(-30 * time.Second), Value: v})
			}
		}
		next, notice, err := EvaluateErrorRateAll(ctx, f, apps, Rule{ID: DefaultErrorRateRuleID, Kind: KindThreshold, ResourceID: DefaultRuleResource, Threshold: 5, Enabled: true},
			DefaultThresholds{ErrorRatePercent: 5, MinRequests: 30}, t0)
		if err != nil {
			t.Fatal(err)
		}
		return Event{Rule: next, BackupMissingNotice: notice}
	}
	for name, evaluate := range map[string]func(*testing.T, []string) Event{"app unhealthy": unhealthy, "5xx": errorRate} {
		t.Run(name, func(t *testing.T) {
			nc, db, spy := newRouteFixture(t, NoiseConfig{}, nil)
			muteWeb(t, db, t0)
			nc.Route(ctx, evaluate(t, []string{"web"}), t0, spy.send)
			if len(spy.events) != 0 {
				t.Fatalf("covered app notified: %+v", spy.events)
			}
			nc = NewNoiseControl(NoiseConfig{}, db, nil, nil)
			nc.Route(ctx, evaluate(t, []string{"web", "api"}), t0, spy.send)
			if len(spy.events) != 1 || !strings.Contains(spy.events[0].BackupMissingNotice, "api") || strings.Contains(spy.events[0].BackupMissingNotice, "web") {
				t.Fatalf("events = %+v, want one notice about api only", spy.events)
			}
		})
	}
}

func TestRecheck_FailedReleaseIsRetriedUntilDelivered(t *testing.T) {
	ctx := context.Background()
	nc, db, spy := newRouteFixture(t, NoiseConfig{}, nil)
	muteWeb(t, db, t0)
	r := webRule("r1")
	r.Firing = true
	nc.Route(ctx, Event{Rule: r}, t0, spy.send)

	after := t0.Add(2 * time.Hour)
	spy.err = errors.New("channel down")
	nc.Recheck(ctx, r, after, spy.send)
	nc.Recheck(ctx, r, after.Add(time.Minute), spy.send)
	failed := 0
	for _, h := range history(t, db) {
		if h.Outcome == OutcomeFailed {
			failed++
		}
	}
	if len(spy.events) != 2 || failed != 1 {
		t.Fatalf("tries = %d, failed rows = %d, want 2 tries in 1 row", len(spy.events), failed)
	}

	restarted := func() *NoiseControl {
		n := NewNoiseControl(NoiseConfig{}, db, nil, nil)
		n.restoreHeld(ctx, r, r, after)
		return n
	}
	spy.err, spy.events = nil, nil
	nc = restarted()
	nc.Recheck(ctx, r, after.Add(2*time.Minute), spy.send)
	nc.Recheck(ctx, r, after.Add(3*time.Minute), spy.send)
	if len(spy.events) != 1 {
		t.Fatalf("sent %d times after the channel came back, want 1", len(spy.events))
	}
	restarted().Recheck(ctx, r, after.Add(4*time.Minute), spy.send)
	if len(spy.events) != 1 {
		t.Fatal("a delivered notice was repeated after a restart")
	}
}

func TestEngine_MutedAppBouncingDoesNotHideAnotherApp(t *testing.T) {
	ctx := context.Background()
	clock := time.Now()
	db := newTestDB(t)
	muteWeb(t, db, clock)
	rules := newFakeRuleStore(Rule{ID: "default-app-unhealthy", Name: "An app is failing its health check", Kind: KindAppUnhealthy,
		ResourceID: DefaultRuleResource, NotifyURL: "https://hooks.example.test/a", Enabled: true})
	spy := &spyNotifier{}
	engine := newTestEngine(rules, nil, nil, nil, spy)
	engine.clock = func() time.Time { return clock }
	engine.SetNoiseControl(NewNoiseControl(NoiseConfig{FlapThreshold: DefaultFlapThreshold, FlapWindow: DefaultFlapWindow}, db, nil, nil))
	tick := func(apps ...string) {
		t.Helper()
		var down fixedAppHealth
		for _, app := range apps {
			down = append(down, UnhealthyApp{Container: app + "-1", Service: app})
		}
		engine.appHealth = down
		clock = clock.Add(time.Second)
		if err := engine.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for range DefaultFlapThreshold + 1 {
		tick("web")
		tick()
	}
	if n := len(spy.calls()); n != 0 {
		t.Fatalf("muted app notified %d times", n)
	}
	tick("api")
	if calls := spy.calls(); len(calls) != 1 || calls[0].Headline != "" || !strings.Contains(calls[0].BackupMissingNotice, "api-1") {
		t.Fatalf("calls = %+v, want one plain notice about api", calls)
	}
}

func TestRecheck_FailedReleaseBacksOff(t *testing.T) {
	ctx := context.Background()
	nc, db, _ := newRouteFixture(t, NoiseConfig{}, nil)
	muteWeb(t, db, t0)
	r := webRule("r1")
	clock := t0.Add(2 * time.Hour)
	start := clock
	var tries []time.Duration
	send := func(context.Context, Event) error {
		tries = append(tries, clock.Sub(start))
		return errRouteRateLimited
	}
	nc.Route(ctx, Event{Rule: r}, t0, send)
	for clock.Sub(start) <= 30*time.Minute {
		nc.Sweep(ctx, clock, send)
		clock = clock.Add(30 * time.Second)
	}
	want := []time.Duration{0, time.Minute, 3 * time.Minute, 8 * time.Minute, 18 * time.Minute, 28 * time.Minute}
	if !slices.Equal(tries, want) {
		t.Fatalf("tries at %v, want %v", tries, want)
	}
	for i, tt := range []struct {
		reason error
		again  bool
	}{{errRouteRateLimited, false}, {errRouteRateLimited, true}, {errRouteQuiet, false}, {errRouteQuiet, true}} {
		if got := nc.heldAgain("r1", "chn_a", tt.reason); got != tt.again {
			t.Errorf("step %d: heldAgain = %t, want %t", i, got, tt.again)
		}
	}
}

func TestRecheck_ReleaseSaysWhatIsWrongNow(t *testing.T) {
	ctx := context.Background()
	nc, db, spy := newRouteFixture(t, NoiseConfig{}, nil)
	muteWeb(t, db, t0)
	r := webRule("r1")
	nc.Route(ctx, Event{Rule: r, BackupMissingNotice: "old"}, t0, spy.send)
	nc.refreshHeld(ctx, Event{Rule: r, BackupMissingNotice: "new"}, t0.Add(time.Minute))
	nc.refreshHeld(ctx, Event{Rule: r}, t0.Add(2*time.Minute)) // nothing to say keeps the last text
	nc.Recheck(ctx, r, t0.Add(2*time.Hour), spy.send)
	if len(spy.events) != 1 || spy.events[0].BackupMissingNotice != "new" {
		t.Fatalf("events = %+v, want the current text", spy.events)
	}
}
