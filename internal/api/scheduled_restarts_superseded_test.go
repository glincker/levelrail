package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestRestartSchedule_MissedOfficeHoursApplyOnlyTheLatest(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedApp(t, db, "web")
	inc, err := db.EnsureServiceIncarnation(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	// Down from Monday 07:00 to Tuesday 10:00: start, stop, then start again fell due.
	set := "2026-11-06T12:00:00Z"
	for _, s := range []store.AppRestartSchedule{
		{Action: store.AppScheduleActionStart, Schedule: "0 8 * * 1-5", NextRunAt: "2026-11-09T08:00:00Z"},
		{Action: store.AppScheduleActionStop, Schedule: "0 19 * * 1-5", NextRunAt: "2026-11-09T19:00:00Z"},
	} {
		s.AppName, s.Timezone, s.Incarnation, s.SetAt = "web", "UTC", inc, set
		if err := db.SetAppRestartSchedule(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rt.SweepAppRestartSchedules(ctx, time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Suspended {
		t.Fatal("app stopped during office hours by a superseded stop")
	}
	stop, err := db.GetAppRestartSchedule(ctx, "web", store.AppScheduleActionStop)
	if err != nil || stop == nil || stop.LastStatus != store.AppRestartStatusSkipped || stop.NextRunAt != "2026-11-10T19:00:00Z" {
		t.Fatalf("stop row = %+v, %v", stop, err)
	}
}
