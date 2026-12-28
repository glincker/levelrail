package scheduledeploy

import (
	"context"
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

func (f *rebuildFake) SaveAppRebuildSchedule(_ context.Context, s store.AppRebuildSchedule) error {
	f.s = s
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
