package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuildSleepFleetCountsAndReclaimedMemory(t *testing.T) {
	mem := int64(256 << 20)
	res := &store.ServiceResources{MemoryBytes: mem}
	svcs := []store.DesiredService{
		{Name: "idle", Resources: res},
		{Name: "busy", Resources: res},
		{Name: "hidden", Resources: res},
	}
	now := time.Now()
	rows := []store.AppSleep{
		{ServiceName: "busy", IdleMinutes: 30},
		{ServiceName: "idle", IdleMinutes: 30, Sleeping: true},
		{ServiceName: "hidden", IdleMinutes: 30, Sleeping: true, Since: now},
		{ServiceName: "off", IdleMinutes: 0},
	}
	used := int64(100 << 20)
	got := buildSleepFleet(rows, svcs, map[string]*int64{"idle": &used}, func(name string) bool { return name != "hidden" })
	if got.Enabled != 2 || got.Sleeping != 1 || got.ReclaimedBytes != used {
		t.Fatalf("fleet = %+v, want 2 enabled, 1 asleep, %d reclaimed", got, used)
	}
	if len(got.Apps) != 2 || got.Apps[0].Name != "idle" {
		t.Errorf("apps = %+v, want the sleeping app first and hidden/disabled omitted", got.Apps)
	}
}

// The copy Levelrail keeps of a past deploy is not an app of its own, nor a stack.
func TestRetainedDeployCopyIsNotCounted(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveApp(ctx, store.App{ID: "web", Name: "web", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web", "web-depabc"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, AppID: "web", Image: "nginx:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetAppSleepIdle(ctx, name, 10, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := db.NameCollisions(ctx); err != nil || len(got) != 1 {
		t.Fatalf("a real second service must still collide: %v, %v", got, err)
	}
	if err := db.SaveDeployURL(ctx, store.DeployURL{ServiceName: "web-depabc", AppName: "web", AttemptID: "dep_abc", Host: "abc.example.com"}); err != nil {
		t.Fatal(err)
	}
	if got, err := db.NameCollisions(ctx); err != nil || len(got) != 0 {
		t.Errorf("collisions = %v, err = %v, want none", got, err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/sleep", ""))
	var fleet sleepFleetResource
	if err := json.Unmarshal(rec.Body.Bytes(), &fleet); err != nil {
		t.Fatalf("%d %s: %v", rec.Code, rec.Body.String(), err)
	}
	if fleet.Enabled != 1 || len(fleet.Apps) != 1 || fleet.Apps[0].Name != "web" {
		t.Errorf("fleet = %+v, want only web", fleet)
	}
}
