package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestRestoreScheduleAttention_NoBackupTargetClearsOnNewerPoint(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80, ProjectID: "p1", Volumes: []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web", "p1"); err != nil {
		t.Fatal(err)
	}
	schedule := restoreSchedule{Enabled: true, Cron: "0 3 * * *", Keep: 2}
	val := `"{\"p1\":{\"enabled\":true,\"cron\":\"0 3 * * *\",\"keep\":2}}"`
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyProjectRestoreSchedules, []byte(val), "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.runScheduledRestorePoint(ctx, "p1", schedule, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.restoreScheduleAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || !strings.Contains(items[0].Detail, "no backup target") {
		t.Fatalf("items = %+v, want the missed restore point", items)
	}
	seedScheduledPoint(t, rt, "p1", "good", restoreScheduleCreator, store.RestorePointReady, time.Now())
	if got := rt.restoreScheduleAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("after a good point = %+v", got)
	}
}
