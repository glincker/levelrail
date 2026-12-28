package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestScheduleFailingAttention_DeployClearsOnNextGoodRun(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSchedule(ctx, "web", "0 3 * * *", "main", "UTC", true); err != nil {
		t.Fatal(err)
	}
	record := func(status string, at time.Time) {
		t.Helper()
		if err := db.RecordAppScheduleHistory(ctx, store.AppScheduleHistoryEntry{
			ServiceName: "web", ScheduledFor: at, FiredAt: at, Status: status, Reason: "no branch",
		}); err != nil {
			t.Fatal(err)
		}
	}
	record(store.AppScheduleHistoryFailed, time.Now().Add(-2*time.Hour))
	record(store.AppScheduleHistorySkippedFreeze, time.Now().Add(-time.Hour))
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.scheduleFailingAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Title != "Scheduled deploy of web failed" {
		t.Fatalf("items = %+v, want one failed deploy", items)
	}
	record(store.AppScheduleHistoryFired, time.Now())
	if got := rt.scheduleFailingAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("after a good run = %+v", got)
	}
}

func TestScheduleFailingAttention_RebuildClearsOnNextGoodRun(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAppRebuildSchedule(ctx, store.AppRebuildSchedule{AppName: "web", Cron: "0 3 * * *", Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordAppRebuildResult(ctx, "web", time.Now().Add(-time.Hour), "failed: clone refused"); err != nil {
		t.Fatal(err)
	}
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.scheduleFailingAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Title != "Scheduled rebuild of web failed" {
		t.Fatalf("items = %+v, want one failed rebuild", items)
	}
	if err := db.RecordAppRebuildResult(ctx, "web", time.Now(), "started"); err != nil {
		t.Fatal(err)
	}
	if got := rt.scheduleFailingAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("after a good run = %+v", got)
	}
}

func TestScheduleFailingAttention_RestartClearsOnSuccess(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppRestartSchedule(ctx, store.AppRestartSchedule{
		AppName: "web", Action: store.AppScheduleActionRestart, Schedule: "0 3 * * *", Timezone: "UTC", NextRunAt: "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	record := func(status, reason string, failures int) {
		t.Helper()
		row, err := db.GetAppRestartSchedule(ctx, "web", store.AppScheduleActionRestart)
		if err != nil || row == nil {
			t.Fatalf("get schedule: %v", err)
		}
		ok, err := db.RecordAppRestartRun(ctx, *row, time.Now().UTC().Format(time.RFC3339), status, reason, failures, row.NextRunAt)
		if err != nil || !ok {
			t.Fatalf("record run: ok=%v err=%v", ok, err)
		}
	}
	record(store.AppRestartStatusFailed, "restart failed", 2)
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.scheduleFailingAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Title != "Scheduled restart of web is failing" || !strings.Contains(items[0].Detail, "2 failed runs") {
		t.Fatalf("items = %+v, want one failing restart", items)
	}
	record(store.AppRestartStatusSucceeded, "", 0)
	if got := rt.scheduleFailingAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("after success = %+v", got)
	}
}
