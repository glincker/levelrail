package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/store"
)

func TestPausedBackupItem_AgeAndNeverRan(t *testing.T) {
	before := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name, last string
		want       bool
	}{
		{"old good backup", "2026-01-01T00:00:00Z", true},
		{"recent good backup", "2026-01-11T00:00:00Z", false},
		{"never ran", "", true},
	}
	for _, tc := range cases {
		if _, ok := pausedBackupItem("db", "db", tc.last, before, map[string]string{}); ok != tc.want {
			t.Errorf("%s: raised = %v, want %v", tc.name, ok, tc.want)
		}
	}
}

func TestDisabledTaskAttentionItems_ListsOldDisabledTaskOnce(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx"}); err != nil {
		t.Fatal(err)
	}
	for id, age := range map[string]time.Duration{"web-t": 90 * 24 * time.Hour, "new-t": time.Hour} {
		err := db.SaveScheduledTask(ctx, store.ScheduledTask{ID: id, ServiceName: "web", Name: id,
			Schedule: "0 0 * * *", Command: []string{"true"}, CreatedAt: time.Now().Add(-age)})
		if err != nil {
			t.Fatal(err)
		}
	}
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.disabledTaskAttentionItems(r, []string{AbilityRead}, time.Now())
	if len(items) != 1 || items[0].ID != attention.KindTaskDisabled+":web-t" {
		t.Fatalf("items = %+v, want only web-t", items)
	}
}

type pausedMonitorStub struct {
	MonitorService
	monitors []monitor.Monitor
}

func (s pausedMonitorStub) List(context.Context) ([]monitor.Monitor, error) { return s.monitors, nil }

func (s pausedMonitorStub) Results(context.Context, string, time.Duration, int) (monitor.History, error) {
	return monitor.History{}, nil
}

func TestPausedMonitorAttentionItems_ListsOnlyOldPaused(t *testing.T) {
	rt, db := newTestRouter(t)
	old := time.Now().Add(-90 * 24 * time.Hour)
	rt.SetMonitors(pausedMonitorStub{monitors: []monitor.Monitor{
		{ID: "old", Name: "site", CreatedAt: old},
		{ID: "new", Name: "fresh", CreatedAt: time.Now()},
		{ID: "on", Name: "live", Enabled: true, CreatedAt: old},
	}})
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.pausedMonitorAttentionItems(r, []string{AbilityRead}, time.Now())
	if len(items) != 1 || items[0].Subject != "old" {
		t.Fatalf("items = %+v, want only the old paused monitor", items)
	}
}
