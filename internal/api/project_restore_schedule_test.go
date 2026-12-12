package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

func TestRestoreSchedule_ValidateAndDue(t *testing.T) {
	t.Parallel()
	hour := time.Hour
	if err := (restoreSchedule{Cron: "0 3 * * *", Keep: 3}).validate(hour, 10); err != nil {
		t.Fatalf("daily schedule refused: %v", err)
	}
	for name, s := range map[string]restoreSchedule{
		"bad cron":      {Cron: "nope", Keep: 3},
		"too frequent":  {Cron: "*/5 * * * *", Keep: 3},
		"keep zero":     {Cron: "0 3 * * *", Keep: 0},
		"keep over cap": {Cron: "0 3 * * *", Keep: 11},
	} {
		if err := s.validate(hour, 10); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	s := restoreSchedule{Enabled: true, Cron: "0 3 * * *", Keep: 3}
	last := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	if s.due(last, time.Date(2026, 12, 11, 2, 59, 0, 0, time.UTC)) {
		t.Error("not due before the next 03:00")
	}
	if !s.due(last, time.Date(2026, 12, 11, 3, 0, 5, 0, time.UTC)) {
		t.Error("due once 03:00 has passed")
	}
	if !s.due(time.Time{}, last) {
		t.Error("never run is due")
	}
}

func seedScheduledPoint(t *testing.T, rt *Router, project, id, by, status string, at time.Time) {
	t.Helper()
	pt := store.ProjectRestorePoint{ID: id, ProjectID: project, Status: store.RestorePointRunning, CreatedBy: by, CreatedAt: at.UTC().Format(time.RFC3339), Items: []store.ProjectRestorePointItem{}}
	if err := rt.projectRestorePoints.CreateProjectRestorePoint(context.Background(), pt); err != nil {
		t.Fatal(err)
	}
	if err := rt.projectRestorePoints.SetProjectRestorePointStatus(context.Background(), id, status, ""); err != nil {
		t.Fatal(err)
	}
}

func TestPruneScheduledRestorePoints_OnlyScheduleOnes(t *testing.T) {
	t.Parallel()
	rt, p, _ := restoreFixture(t)
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	seedScheduledPoint(t, rt, p.ID, "manual", "alice", store.RestorePointReady, base)
	seedScheduledPoint(t, rt, p.ID, "safety", "bob", store.RestorePointReady, base.Add(time.Hour))
	seedScheduledPoint(t, rt, p.ID, "s1", restoreScheduleCreator, store.RestorePointReady, base.Add(2*time.Hour))
	seedScheduledPoint(t, rt, p.ID, "s2", restoreScheduleCreator, store.RestorePointReady, base.Add(3*time.Hour))
	seedScheduledPoint(t, rt, p.ID, "s3", restoreScheduleCreator, store.RestorePointPartial, base.Add(4*time.Hour))
	seedScheduledPoint(t, rt, p.ID, "f_old", restoreScheduleCreator, store.RestorePointFailed, base.Add(90*time.Minute))
	seedScheduledPoint(t, rt, p.ID, "f_new", restoreScheduleCreator, store.RestorePointFailed, base.Add(5*time.Hour))
	rt.pruneScheduledRestorePoints(context.Background(), &restoreFakeDoer{}, p.ID, 2)
	got, err := rt.projectRestorePoints.ListProjectRestorePoints(context.Background(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, pt := range got {
		have[pt.ID] = true
	}
	for _, id := range []string{"manual", "safety", "s2", "s3", "f_new"} {
		if !have[id] {
			t.Errorf("%s must be kept", id)
		}
	}
	for _, id := range []string{"s1", "f_old"} {
		if have[id] {
			t.Errorf("%s must be pruned", id)
		}
	}
}

func TestSystemCaller_OnlyAllowlistedRoutesOfItsProject(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, n := range []string{"web", "other"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: n, Image: "img:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	d := rt.restoreScheduleDoer([]string{"web"}, []string{"pg"})
	denied := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/apps"},
		{http.MethodGet, "/api/v1/apps/other/deploy-attempts"},
		{http.MethodDelete, "/api/v1/apps/web"},
		{http.MethodGet, "/api/v1/backup-targets"},
		{http.MethodPost, "/api/v1/databases/pg/backups/h1/verify"},
		{http.MethodGet, "/api/v1/databases/other/backups"},
		{http.MethodDelete, "/api/v1/databases/pg/backups/h1"},
		{http.MethodGet, "/api/v1/updates/restore-points"},
		{http.MethodPost, "/api/v1/projects/p1/restore-points/x/restore"},
	}
	for _, c := range denied {
		err := d.Do(ctx, c.method, c.path, nil, nil)
		if !iac.IsDenied(err) {
			t.Errorf("%s %s: want denied, got %v", c.method, c.path, err)
		}
	}
	var se *iac.StatusError
	err := d.Do(ctx, http.MethodGet, "/api/v1/apps/web/deploy-attempts", nil, nil)
	if errors.As(err, &se) && (se.Status == http.StatusForbidden || se.Status == http.StatusUnauthorized) {
		t.Errorf("own app route must pass the gate, got %v", err)
	}
	// The principal exists only in process: a plain request with no credentials stays refused.
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/apps/web/deploy-attempts", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated request got %d", rec.Code)
	}
}

func TestRunScheduledRestorePoint_NoBackupTargetIsVisibleSkip(t *testing.T) {
	t.Parallel()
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
	pt, err := rt.runScheduledRestorePoint(ctx, "p1", restoreSchedule{Enabled: true, Cron: "0 3 * * *", Keep: 2}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if pt.CreatedBy != restoreScheduleCreator || pt.Status != store.RestorePointFailed || !strings.Contains(pt.Error, "no backup target") {
		t.Fatalf("want a failed scheduled point with a reason, got %+v", pt)
	}
}

func TestRestoreScheduleRoutes_SaveAndRead(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	if rt.projectRestorePoints == nil {
		t.Skip("store has no restore point support")
	}
	if err := db.SaveProject(context.Background(), store.Project{ID: "p1", Name: "p1", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, rt, db)
	do := func(method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/projects/p1/restore-schedule", strings.NewReader(body))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := do(http.MethodPut, `{"enabled":true,"cron":"*/5 * * * *","keep":3}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("too frequent schedule got %d: %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPut, `{"enabled":true,"cron":"0 3 * * *","keep":3}`); rec.Code != http.StatusOK {
		t.Fatalf("save got %d: %s", rec.Code, rec.Body)
	}
	rec := do(http.MethodGet, "")
	var got restoreScheduleResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !got.Enabled || got.Cron != "0 3 * * *" || got.Keep != 3 || got.NextRunAt == "" {
		t.Fatalf("read back %d %s err=%v", rec.Code, rec.Body, err)
	}
}

func TestManualRestoreActor_CannotPoseAsSchedule(t *testing.T) {
	t.Parallel()
	if got := manualRestoreActor("schedule"); got == restoreScheduleCreator {
		t.Fatal("a user named schedule must not match the worker marker")
	}
	if got := manualRestoreActor(restoreScheduleCreator); got == restoreScheduleCreator {
		t.Fatal("the marker itself must be escaped on the manual path")
	}
	rt, p, _ := restoreFixture(t)
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	seedScheduledPoint(t, rt, p.ID, "m1", manualRestoreActor("schedule"), store.RestorePointReady, base)
	seedScheduledPoint(t, rt, p.ID, "m2", manualRestoreActor(restoreScheduleCreator), store.RestorePointReady, base.Add(time.Hour))
	seedScheduledPoint(t, rt, p.ID, "s1", restoreScheduleCreator, store.RestorePointReady, base.Add(2*time.Hour))
	rt.pruneScheduledRestorePoints(context.Background(), &restoreFakeDoer{}, p.ID, 0)
	got, err := rt.projectRestorePoints.ListProjectRestorePoints(context.Background(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, pt := range got {
		have[pt.ID] = true
	}
	if !have["m1"] || !have["m2"] || !have["s1"] {
		t.Fatalf("manual points kept and keep clamped to 1, got %v", have)
	}
}
