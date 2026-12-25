package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/store"
)

func spreadCall[T any](t *testing.T, h http.Handler, req *http.Request, want int) T {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %s = %d %s, want %d", req.Method, req.URL.Path, w.Code, w.Body.String(), want)
	}
	var out T
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func TestScheduleSpreadDetectApplyRefuseUndo(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	h := rt.Handler()
	// At least six hours away, so no move can add or skip a run today.
	hour := 18
	if time.Now().Hour() >= 12 {
		hour = 6
	}
	cron := fmt.Sprintf("0 %d * * *", hour)
	for _, name := range []string{"a", "b", "c"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx", ExecEnabled: true}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveScheduledTask(ctx, store.ScheduledTask{ID: "st_" + name, ServiceName: name, Name: "nightly", Command: []string{"true"},
			Schedule: cron, Timezone: "Local", Enabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	cronOf := func(id string) string {
		task, err := db.GetScheduledTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return task.Schedule
	}
	planBody := fmt.Sprintf(`{"window":"%02d:00-%02d:00"}`, hour, hour+1)
	plan := spreadCall[apiclient.SpreadPlan](t, h, authedRequest(t, cookie, http.MethodPost, "/api/v1/schedules/spread/plan", planBody), http.StatusOK)
	if len(plan.Pressure.Spots) != 1 || plan.Pressure.Spots[0].Count != 3 {
		t.Fatalf("spots = %+v", plan.Pressure.Spots)
	}
	if len(plan.Rows) != 2 || plan.Rows[0].ID != "task:b/st_b" || !plan.Rows[0].Selected || plan.Rows[0].OldCron != cron {
		t.Fatalf("rows = %+v", plan.Rows)
	}
	apply := func(c *http.Cookie, req apiclient.SpreadApplyRequest, want int) apiclient.SpreadApplyResult {
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		return spreadCall[apiclient.SpreadApplyResult](t, h, authedRequest(t, c, http.MethodPost, "/api/v1/schedules/spread/apply", string(raw)), want)
	}
	req := apiclient.SpreadApplyRequest{Rows: plan.Rows, PlanHash: plan.PlanHash}

	forged := req
	forged.PlanHash = "00"
	apply(cookie, forged, http.StatusConflict)

	// A caller who may not change jobs is refused per row and nothing moves.
	weak := storeUserWithAbilitiesForTest(t, db, "deployer@example.com", []string{AbilityRead, AbilityDeploy})
	for _, it := range apply(sessionCookieForTest(t, rt, weak.ID), req, http.StatusOK).Items {
		if it.Status != apiclient.SpreadRefused {
			t.Fatalf("weak caller: %+v", it)
		}
	}
	if cronOf("st_b") != cron || cronOf("st_c") != cron {
		t.Fatal("refused apply changed a job")
	}

	// c changes after the plan, so only b moves.
	changed, err := db.GetScheduledTask(ctx, "st_c")
	if err != nil {
		t.Fatal(err)
	}
	changed.Schedule = "30 12 * * *"
	if err := db.UpdateScheduledTaskConfig(ctx, changed, time.Now()); err != nil {
		t.Fatal(err)
	}
	res := apply(cookie, req, http.StatusOK)
	if len(res.Items) != 2 || res.Items[0].Status != apiclient.SpreadApplied || res.Items[1].Status != apiclient.SpreadChanged || res.Undo == nil {
		t.Fatalf("apply = %+v", res.Items)
	}
	if cronOf("st_b") != plan.Rows[0].NewCron || cronOf("st_c") != "30 12 * * *" {
		t.Fatalf("b=%q c=%q", cronOf("st_b"), cronOf("st_c"))
	}

	back := apply(cookie, *res.Undo, http.StatusOK)
	if len(back.Items) != 1 || back.Items[0].Status != apiclient.SpreadApplied || cronOf("st_b") != cron {
		t.Fatalf("undo = %+v b=%q", back.Items, cronOf("st_b"))
	}
}

func TestBackupTimesAreShownInUTCWhateverTheHostZone(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone data")
	}
	was := time.Local
	time.Local = ny
	t.Cleanup(func() { time.Local = was })
	b := &scheduleBuilder{now: time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC), end: time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC), perItem: 1}
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bkt_1", Name: "t", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "data", CreatedAt: "2026-06-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseBackupSchedule(ctx, "main", "bkt_1", "0 3 * * *", 0, 0); err != nil {
		t.Fatal(err)
	}
	all := func(string) bool { return true }
	if err := rt.addBackupSchedules(ctx, b, db, all, all); err != nil {
		t.Fatal(err)
	}
	if len(b.items) != 1 || b.items[0].At != "2026-06-11T03:00:00Z" || b.items[0].Timezone != "UTC" {
		t.Fatalf("items = %+v", b.items)
	}
}
