package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type pauseFixture struct {
	cutOffFixture
}

func newPauseFixture(t *testing.T, apps ...string) pauseFixture {
	t.Helper()
	f := pauseFixture{newCutOffFixture(t)}
	for _, name := range apps {
		f.must(f.db.SaveDesiredService(f.ctx, DesiredService{Name: name, Image: "nginx:1"}))
	}
	return f
}

// pause does what a restore does to stop app.
func (f pauseFixture) pause(id, app string) {
	f.t.Helper()
	f.must(f.db.PauseAppForRestore(f.ctx, id, app))
	f.must(f.db.UpdateServiceSuspended(WithRestorePause(f.ctx, id), app, true))
}

func (f pauseFixture) suspended(app string) bool {
	f.t.Helper()
	svc, err := f.db.GetDesiredService(f.ctx, app)
	f.must(err)
	return svc.Suspended
}

func (f pauseFixture) starts(id, app string) bool {
	f.t.Helper()
	starts, err := f.db.RestorePauseStarts(f.ctx, id, app)
	f.must(err)
	return starts
}

func TestRestorePause_OnlyTheLastRestoreStartsTheApp(t *testing.T) {
	f := newPauseFixture(t, "web")
	f.pause("r1", "web")
	for name, ctx := range map[string]context.Context{"by hand": f.ctx, "after volume work": WithVolumeWorkStart(f.ctx)} {
		if err := f.db.UpdateServiceSuspended(ctx, "web", false); !errors.Is(err, ErrStartHeldByVolumeWork) {
			t.Errorf("start %s = %v, want it held", name, err)
		}
	}
	f.pause("r2", "web")
	if f.starts("r1", "web") {
		t.Error("the first restore may start the app under the second")
	}
	if err := f.db.UpdateServiceSuspended(WithRestorePause(f.ctx, "r1"), "web", false); !errors.Is(err, ErrStartHeldByVolumeWork) {
		t.Errorf("start by the first restore = %v, want it held", err)
	}
	f.must(f.db.EndRestoreAppPause(f.ctx, "r1", "web", false))
	if !f.starts("r2", "web") {
		t.Fatal("the last restore does not start the app")
	}
	f.must(f.db.UpdateServiceSuspended(WithRestorePause(f.ctx, "r2"), "web", false))
	f.must(f.db.EndRestoreAppPause(f.ctx, "r2", "web", false))
	if f.suspended("web") {
		t.Error("app still stopped")
	}
}

func TestRestorePause_StopByHandOutlastsIt(t *testing.T) {
	f := newPauseFixture(t, "web")
	f.pause("r1", "web")
	f.must(f.db.UpdateServiceSuspended(f.ctx, "web", true))
	f.pause("r2", "web")
	for _, id := range []string{"r1", "r2"} {
		if f.starts(id, "web") {
			t.Errorf("%s would start an app stopped by hand", id)
		}
		if err := f.db.UpdateServiceSuspended(WithRestorePause(f.ctx, id), "web", false); err == nil {
			t.Errorf("%s started an app stopped by hand", id)
		}
		f.must(f.db.EndRestoreAppPause(f.ctx, id, "web", false))
	}
	f.must(f.db.UpdateServiceSuspended(f.ctx, "web", false))
}

func TestRecoverInterruptedRuns_PausedApps(t *testing.T) {
	f := newPauseFixture(t, "asleep", "byhand", "web")
	f.must(f.db.StartRestoreHistory(f.ctx, RestoreHistory{ID: "r1", DatabaseName: "orders", BackupHistoryID: "bkh_1", StartedAt: "2026-12-28T00:00:00Z"}))
	f.must(f.db.SetAppSleepIdle(f.ctx, "asleep", 30, time.Now()))
	f.must(f.db.SetAppSleeping(f.ctx, "asleep", true, time.Now()))
	f.must(f.db.UpdateServiceSuspended(f.ctx, "asleep", true))
	for _, app := range []string{"asleep", "byhand", "web"} {
		f.pause("r1", app)
	}
	f.must(f.db.UpdateServiceSuspended(f.ctx, "byhand", true))

	for range 2 {
		_, err := f.db.RecoverInterruptedRuns(f.ctx, time.Now())
		f.must(err)
	}
	h, err := f.db.GetRestoreHistory(f.ctx, "r1")
	f.must(err)
	if h.Status != BackupStatusFailed || h.Error != RunInterruptedMessage {
		t.Errorf("history = %q %q, want failed without app names", h.Status, h.Error)
	}
	left, err := f.db.ListAppsLeftStopped(f.ctx, "orders")
	f.must(err)
	if !slices.Equal(left["r1"], []string{"asleep", "web"}) {
		t.Errorf("left stopped = %v, want asleep and web", left)
	}
	for app, want := range map[string]int{"asleep": 1, "byhand": 0, "web": 1} {
		events, err := f.db.ListAppEvents(f.ctx, app, nil, time.Time{}, []string{AppEventSuspend}, 10)
		f.must(err)
		if len(events) != want {
			t.Errorf("%s has %d events, want %d", app, len(events), want)
		}
		if !f.suspended(app) {
			t.Errorf("%s was started", app)
		}
	}
	if a, err := f.db.GetAppSleep(f.ctx, "asleep"); err != nil || a.Sleeping {
		t.Errorf("sleep = %+v, %v, want it stopped so no traffic wakes it", a, err)
	}
	f.must(f.db.UpdateServiceSuspended(f.ctx, "web", false))
}
