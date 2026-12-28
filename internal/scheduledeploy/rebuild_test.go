package scheduledeploy

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type rebuildFake struct {
	s     store.AppRebuildSchedule
	fired int
}

func (f *rebuildFake) ListAppRebuildSchedules(context.Context) ([]store.AppRebuildSchedule, error) {
	return []store.AppRebuildSchedule{f.s}, nil
}

func (f *rebuildFake) ArmAppRebuildSchedule(_ context.Context, _ store.AppRebuildSchedule, next time.Time) (bool, error) {
	f.s.NextFireAt = next
	return true, nil
}

func (f *rebuildFake) RecordAppRebuildResult(_ context.Context, _ string, fired time.Time, result string) error {
	f.s.LastFired, f.s.LastResult = fired, result
	return nil
}

func (f *rebuildFake) TriggerScheduledRebuild(context.Context, string) (string, error) {
	f.fired++
	return "queued", nil
}

func TestRebuilderFiresOncePerDueTime(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f := &rebuildFake{s: store.AppRebuildSchedule{AppName: "web", Cron: "0 4 * * 0", Timezone: "UTC"}}
	r := &Rebuilder{Store: f, Trigger: f, Now: func() time.Time { return now }}
	for _, at := range []time.Time{now, now.Add(time.Hour), now.AddDate(0, 0, 7), now.AddDate(0, 0, 7).Add(time.Minute)} {
		now = at
		if err := r.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if f.fired != 1 || f.s.LastResult != "queued" {
		t.Fatalf("fired = %d, result = %q", f.fired, f.s.LastResult)
	}
}

type rebuildTriggerFunc func()

func (f rebuildTriggerFunc) TriggerScheduledRebuild(context.Context, string) (string, error) {
	f()
	return "queued", nil
}

func TestRebuilderKeepsChangesMadeDuringARun(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	due := store.AppRebuildSchedule{AppName: "web", Cron: "0 4 * * 0", Timezone: "UTC", NextFireAt: now.Add(-time.Minute)}
	edited := store.AppRebuildSchedule{AppName: "web", Cron: "0 5 * * 1", Timezone: "UTC", NextFireAt: now.AddDate(0, 0, 3)}
	var during func()
	r := &Rebuilder{Store: db, Trigger: rebuildTriggerFunc(func() { during() }), Now: func() time.Time { return now }}
	run := func(change func() error) (store.AppRebuildSchedule, bool) {
		t.Helper()
		if err := db.SaveAppRebuildSchedule(ctx, due); err != nil {
			t.Fatal(err)
		}
		ran := false
		during = func() {
			ran = true
			if err := change(); err != nil {
				t.Error(err)
			}
		}
		if err := r.Tick(ctx); err != nil || !ran {
			t.Fatalf("tick = %v, ran = %v", err, ran)
		}
		s, found, err := db.GetAppRebuildSchedule(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		return s, found
	}
	if s, _ := run(func() error { return db.SaveAppRebuildSchedule(ctx, edited) }); s.Cron != edited.Cron || !s.NextFireAt.Equal(edited.NextFireAt) || s.LastResult != "queued" {
		t.Errorf("edited schedule = %+v", s)
	}
	if s, found := run(func() error { return db.DeleteAppRebuildSchedule(ctx, "web") }); found {
		t.Errorf("a deleted schedule came back: %+v", s)
	}
	if armed, err := db.ArmAppRebuildSchedule(ctx, due, now); err != nil || armed {
		t.Errorf("armed a schedule that is gone: %v %v", armed, err)
	}
}
