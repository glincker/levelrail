package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/wakeahead"
)

func TestWakeAheadTick(t *testing.T) {
	now := time.Date(2026, 3, 20, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name        string
		enabled     string
		sleptReason string
		stopped     bool
		used        bool
		deploying   bool
		sleepCron   string
		wakeCron    string
		wantResult  string // empty means no early wake
	}{
		{name: "off by default", sleptReason: store.SleepReasonIdleTimeout},
		{name: "put to sleep by a person", enabled: "true", sleptReason: store.SleepReasonManual},
		{name: "stopped by a person", enabled: "true", sleptReason: store.SleepReasonIdleTimeout, stopped: true},
		{name: "deploy running", enabled: "true", sleptReason: store.SleepReasonIdleTimeout, deploying: true},
		{name: "sleep schedule fired while asleep", enabled: "true", sleptReason: store.SleepReasonIdleTimeout, sleepCron: "30 8 * * *"},
		{name: "schedule woke it again", enabled: "true", sleptReason: store.SleepReasonIdleTimeout, sleepCron: "15 8 * * *", wakeCron: "45 8 * * *", wantResult: wakeahead.ResultUnused},
		{name: "woken and used", enabled: "true", sleptReason: store.SleepReasonIdleTimeout, used: true, wantResult: wakeahead.ResultHit},
		{name: "woken and unused", enabled: "true", sleptReason: store.SleepReasonIdleTimeout, wantResult: wakeahead.ResultUnused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.enabled != "" {
				t.Setenv("APP_WAKE_AHEAD", tc.enabled)
			}
			ctx := context.Background()
			rt, db := newTestRouter(t)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			event := func(kind, reason string, at time.Time) {
				t.Helper()
				_, err := db.AddSleepEvent(ctx, store.SleepEvent{ServiceName: "web", Kind: kind, Reason: reason, At: at})
				must(err)
			}
			must(db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1", Port: 80}))
			must(db.SetAppSleepIdle(ctx, "web", 30, now.AddDate(0, 0, -20)))
			for d := 14; d >= 1; d-- {
				event(store.SleepEventWoke, store.SleepReasonRequest, now.AddDate(0, 0, -d).Add(time.Minute))
			}
			event(store.SleepEventSlept, tc.sleptReason, now.Add(-time.Hour))
			must(db.SetAppSleeping(ctx, "web", true, now.Add(-time.Hour)))
			must(db.UpdateServiceSuspended(ctx, "web", true))
			if tc.deploying {
				must(db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_web", ServiceName: "web", Image: "nginx:2", Source: "api", Status: store.DeployAttemptStatusRunning, StartedAt: now}))
			}
			if tc.sleepCron != "" {
				must(db.CreateSleepSchedule(ctx, store.SleepSchedule{ID: "sch_1", Name: "night", Timezone: "UTC", SleepCron: tc.sleepCron, WakeCron: tc.wakeCron,
					Apps: []string{"web"}, Enabled: true, Created: now.AddDate(0, 0, -20).Format(time.RFC3339)}))
			}
			if tc.stopped {
				must(rt.endSleepOnHandStop(ctx, "web"))
			}

			rt.wakeAheadTick(ctx, now)
			wakes, err := db.ListWakeAheadWakes(ctx, "web")
			must(err)
			if tc.wantResult == "" {
				svc, err := db.GetDesiredService(ctx, "web")
				must(err)
				if len(wakes) != 0 || !svc.Suspended {
					t.Fatalf("woke: %+v suspended=%v", wakes, svc.Suspended)
				}
				return
			}
			if len(wakes) != 1 || wakes[0].Result != wakeahead.ResultPending {
				t.Fatalf("early wakes = %+v", wakes)
			}

			// Asleep again before the window: the same visit is not woken for twice.
			event(store.SleepEventSlept, store.SleepReasonIdleTimeout, now.Add(10*time.Second))
			must(db.SetAppSleeping(ctx, "web", true, now.Add(10*time.Second)))
			if tc.used {
				must(db.SetSleepEventLatency(ctx, wakes[0].SleepEventID, 1000))
				rt.sleepActivity = fakeSleepActivity{snap: appsleep.Snapshot{LastRequest: now.Add(5 * time.Second)}}
			}
			rt.wakeAheadTick(ctx, now.Add(20*time.Second))
			rt.wakeAheadTick(ctx, now.Add(2*time.Hour))
			wakes, err = db.ListWakeAheadWakes(ctx, "web")
			must(err)
			if len(wakes) != 1 || wakes[0].Result != tc.wantResult {
				t.Fatalf("early wakes = %+v, want %s", wakes, tc.wantResult)
			}
		})
	}
}
