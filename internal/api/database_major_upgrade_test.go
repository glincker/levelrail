package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/startorder"
	"github.com/glincker/levelrail/internal/store"
)

type fakeMajorUpgrader struct {
	mu       sync.Mutex
	runs     chan [2]string
	rollback chan string
	discard  chan string
}

func newFakeMajorUpgrader() *fakeMajorUpgrader {
	return &fakeMajorUpgrader{runs: make(chan [2]string, 2), rollback: make(chan string, 2), discard: make(chan string, 2)}
}

func (f *fakeMajorUpgrader) RunMajorUpgrade(_ context.Context, _, name, to string) error {
	f.runs <- [2]string{name, to}
	return nil
}

func (f *fakeMajorUpgrader) Rollback(_ context.Context, id string) error {
	f.rollback <- id
	return nil
}

func (f *fakeMajorUpgrader) DiscardSnapshot(_ context.Context, id string) error {
	f.discard <- id
	return nil
}

func TestCheckMajorUpgrade(t *testing.T) {
	t.Parallel()
	pg := func(v string, pitr bool) *store.DesiredDatabase {
		return &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: v, PITREnabled: pitr}
	}
	tests := []struct {
		name    string
		db      *store.DesiredDatabase
		to      string
		wantMsg string
	}{
		{"valid upgrade", pg("16", false), "17", ""},
		{"skip a major", pg("15", false), "17", ""},
		{"same major", pg("16", false), "16.4", "unchanged"},
		{"downgrade", pg("17", false), "16", "downgrading"},
		{"pitr enabled", pg("16", true), "17", "point-in-time"},
		{"non numeric target", pg("16", false), "latest", "cannot compare"},
		{"bad tag", pg("16", false), "../x", "image tag"},
		{"plain to pgvector same major", pg("17", false), "17-pgvector", ""},
		{"plain to pgvector newer major", pg("16", false), "17-pgvector", ""},
		{"pgvector to newer pgvector", pg("16-pgvector", false), "17-pgvector", ""},
		{"pgvector back to plain", pg("16-pgvector", false), "17", "pgvector image back"},
		{"malformed variant", pg("16", false), "17.4-pgvector", "not a valid pgvector"},
		{"redis refused", &store.DesiredDatabase{Engine: store.EngineRedis, Version: "7"}, "8", "only available for postgres"},
	}
	for _, tt := range tests {
		got := checkMajorUpgrade(tt.db, tt.to)
		if (tt.wantMsg == "") != (got == "") || !strings.Contains(got, tt.wantMsg) {
			t.Errorf("%s: checkMajorUpgrade() = %q, want to contain %q", tt.name, got, tt.wantMsg)
		}
	}
}

func TestMajorUpgradeRoutes(t *testing.T) {
	t.Parallel()
	up := newFakeMajorUpgrader()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithMajorUpgrader(up))
	cookie := loginTestSession(t, rt, db)
	mustCreateDatabase(t, rt, cookie, `{"name":"main","engine":"postgres","version":"16"}`)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}

	if rec := do(http.MethodPost, "/api/v1/databases/main/major-upgrade", `{"version":"17"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("missing confirm: status = %d, want 400", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/v1/databases/main/major-upgrade", `{"version":"16.4","confirm":"main"}`); rec.Code != http.StatusConflict {
		t.Errorf("same major: status = %d, want 409", rec.Code)
	}
	rec := do(http.MethodPost, "/api/v1/databases/main/major-upgrade", `{"version":"17","confirm":"main"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("upgrade: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	select {
	case got := <-up.runs:
		if got != [2]string{"main", "17"} {
			t.Errorf("run = %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("upgrade never started")
	}

	if err := db.StartMajorUpgrade(context.Background(), store.MajorUpgrade{ID: "mu_done", DatabaseName: "main", FromVersion: "16", ToVersion: "17", StartedAt: "2026-10-05T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if rec := do(http.MethodPost, "/api/v1/databases/main/major-upgrade", `{"version":"18","confirm":"main"}`); rec.Code != http.StatusConflict {
		t.Errorf("concurrent upgrade: status = %d, want 409", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/v1/databases/main/major-upgrades/mu_done/rollback", `{"confirm":"main"}`); rec.Code != http.StatusConflict {
		t.Errorf("rollback while running: status = %d, want 409", rec.Code)
	}

	_ = db.UpdateMajorUpgradePhase(context.Background(), "mu_done", "verify", "db-main-data-pre16-x")
	_ = db.FinishMajorUpgrade(context.Background(), "mu_done", store.BackupStatusSucceeded, "", "2026-10-05T00:05:00Z")

	if rec := do(http.MethodPost, "/api/v1/databases/main/major-upgrades/mu_done/rollback", `{"confirm":"nope"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("rollback bad confirm: status = %d, want 400", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/v1/databases/main/major-upgrades/missing/rollback", `{"confirm":"main"}`); rec.Code != http.StatusNotFound {
		t.Errorf("rollback unknown id: status = %d, want 404", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/v1/databases/main/major-upgrades/mu_done/rollback", `{"confirm":"main"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("rollback: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := <-up.rollback; got != "mu_done" {
		t.Errorf("rollback id = %q", got)
	}
	if rec := do(http.MethodDelete, "/api/v1/databases/main/major-upgrades/mu_done/snapshot", ""); rec.Code != http.StatusNoContent {
		t.Errorf("discard: status = %d, want 204", rec.Code)
	}
	if got := <-up.discard; got != "mu_done" {
		t.Errorf("discard id = %q", got)
	}

	list := do(http.MethodGet, "/api/v1/databases/main/major-upgrades", "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"id":"mu_done"`) || !strings.Contains(list.Body.String(), `"snapshot_volume":"db-main-data-pre16-x"`) {
		t.Errorf("list: status = %d, body = %s", list.Code, list.Body.String())
	}
}

type preflightUpgrader struct {
	*fakeMajorUpgrader
	reasons []string
	err     error
	during  func()
}

func (p *preflightUpgrader) PreflightMajorUpgrade(context.Context, string, string) ([]string, error) {
	if p.during != nil {
		p.during()
	}
	return p.reasons, p.err
}

func TestMajorUpgradeMySQLNeedsBackupAndCleanPreflight(t *testing.T) {
	t.Parallel()
	up := &preflightUpgrader{fakeMajorUpgrader: newFakeMajorUpgrader()}
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithMajorUpgrader(up))
	cookie := loginTestSession(t, rt, db)
	mustCreateDatabase(t, rt, cookie, `{"name":"main","engine":"mysql","version":"8.0"}`)
	start := func(want int, contains string) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/major-upgrade", `{"version":"8.4","confirm":"main"}`))
		if rec.Code != want || !strings.Contains(rec.Body.String(), contains) {
			t.Fatalf("status = %d, body = %s, want %d with %q", rec.Code, rec.Body.String(), want, contains)
		}
	}
	start(http.StatusConflict, "no successful backup")

	ctx, now := context.Background(), time.Now().UTC().Format(time.RFC3339)
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "tgt", Name: "t", Provider: "aws", Region: "us-east-1", Bucket: "b", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "b1", DatabaseName: "main", TargetID: "tgt", ObjectKey: "k", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(ctx, "b1", store.BackupStatusSucceeded, 1, "sum", "", now); err != nil {
		t.Fatal(err)
	}
	up.reasons = []string{"user reporting@%"}
	start(http.StatusConflict, "user reporting@%")
	up.reasons, up.err = nil, errors.New("exec failed")
	start(http.StatusConflict, "could not be inspected")
	up.err, up.during = nil, func() {
		if err := db.StartRestoreHistory(ctx, store.RestoreHistory{ID: "rsh_1", DatabaseName: "main", BackupHistoryID: "b1", StartedAt: now}); err != nil {
			t.Error(err)
		}
	}
	start(http.StatusConflict, "a restore of this database is running")
	up.during = nil
	if err := db.FinishRestoreHistory(ctx, "rsh_1", store.BackupStatusSucceeded, "", now); err != nil {
		t.Fatal(err)
	}
	if len(up.runs) != 0 {
		t.Fatal("a refused upgrade was started")
	}
	start(http.StatusAccepted, `"to_version":"8.4"`)
	if got := <-up.runs; got != [2]string{"main", "8.4"} {
		t.Errorf("run = %v", got)
	}
}

func TestStartIsRefusedWhileAMajorUpgradeRuns(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedSuspendedDatabase(t, db, "main")
	if err := db.StartMajorUpgrade(t.Context(), store.MajorUpgrade{ID: "mu_1", DatabaseName: "main", FromVersion: "16", ToVersion: "17", StartedAt: "2026-10-05T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	start := func() int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/start", ""))
		return rec.Code
	}
	if code := start(); code != http.StatusConflict {
		t.Errorf("start = %d, want 409", code)
	}
	_, resp := dbBulkCall(t, rt, cookie, `{"action":"start","names":["main"]}`)
	if got := dbBulkStatuses(resp)["main"]; got != bulkStatusSkipped || resp.Results[0].Message != databaseUpgradingMessage {
		t.Errorf("bulk start = %+v", resp.Results)
	}
	d, err := db.GetDesiredDatabase(t.Context(), "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveProject(t.Context(), store.Project{ID: "proj_1", Name: "demo"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateDatabaseProject(t.Context(), d.Name, "proj_1"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/start", ""))
	if got := decodeProjectLifecycleResponse(t, rec); len(got.FailedDatabases) != 1 || len(got.SucceededDatabases) != 0 {
		t.Errorf("project start = %+v, want main reported as failed", got)
	}
	if err := rt.SetWorkloadSuspended(t.Context(), startorder.Database("main"), false); !errors.Is(err, store.ErrDatabaseUpgradeActive) {
		t.Errorf("ups restore = %v", err)
	}
	if !isSuspended(t, db, "main") {
		t.Fatal("the database was started during the upgrade")
	}
	if err := db.FinishMajorUpgrade(t.Context(), "mu_1", store.BackupStatusSucceeded, "", "2026-10-05T00:01:00Z"); err != nil {
		t.Fatal(err)
	}
	if code := start(); code != http.StatusOK {
		t.Errorf("start after the upgrade = %d, want 200", code)
	}
}

type runningPITR struct{ PITRRestoreHistoryStore }

func (runningPITR) ListPITRRestoreHistory(context.Context, string) ([]store.PITRRestoreHistory, error) {
	return []store.PITRRestoreHistory{{ID: "p1", DatabaseName: "main", Status: store.BackupStatusRunning}}, nil
}

func TestMajorUpgradeAndRollbackRefusedDuringOtherVolumeWork(t *testing.T) {
	t.Parallel()
	up, db := newFakeMajorUpgrader(), openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithMajorUpgrader(up))
	cookie := loginTestSession(t, rt, db)
	mustCreateDatabase(t, rt, cookie, `{"name":"main","engine":"postgres","version":"16"}`)
	ctx := t.Context()
	if err := db.StartMajorUpgrade(ctx, store.MajorUpgrade{ID: "mu_1", DatabaseName: "main", FromVersion: "15", ToVersion: "16", StartedAt: "2026-10-05T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateMajorUpgradePhase(ctx, "mu_1", "handover", "snap"); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishMajorUpgrade(ctx, "mu_1", store.BackupStatusSucceeded, "", "2026-10-05T00:05:00Z"); err != nil {
		t.Fatal(err)
	}
	refused := func(contains string) {
		t.Helper()
		for path, body := range map[string]string{"major-upgrade": `{"version":"17","confirm":"main"}`, "major-upgrades/mu_1/rollback": `{"confirm":"main"}`} {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/"+path, body))
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), contains) {
				t.Errorf("%s = %d %s, want 409 with %q", path, rec.Code, rec.Body.String(), contains)
			}
		}
	}
	run := store.DBUpgradeRun{ID: "dbu_1", DatabaseName: "main", Engine: "postgres", FromVersion: "16", ToVersion: "16.1", Kind: "patch", Source: store.DBUpgradeSourceManual, State: store.DBUpgradeStateUpgrading, CreatedAt: "2026-10-10T00:00:00Z"}
	if err := db.CreateDBUpgradeRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	refused("patch or minor upgrade")
	run.State = store.DBUpgradeStateSucceeded
	if err := db.UpdateDBUpgradeRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	rt.pitrRestoreHistory = runningPITR{db}
	refused("point-in-time restore")
	if len(up.runs)+len(up.rollback) != 0 {
		t.Error("a refused request reached the runner")
	}
}

func TestMajorUpgradeRoutes_NotConfigured(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	mustCreateDatabase(t, rt, cookie, `{"name":"main","engine":"postgres","version":"16"}`)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/major-upgrade", `{"version":"17","confirm":"main"}`))
	if rec.Code != http.StatusNotImplemented {
		t.Errorf("status = %d, want 501", rec.Code)
	}
}

func TestMajorUpgradeCheckGoNoGo(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	d := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}
	ok := func(id string, age time.Duration) store.BackupHistory {
		return store.BackupHistory{ID: id, Status: store.BackupStatusSucceeded, FinishedAt: now.Add(-age).Format(time.RFC3339)}
	}
	failed := store.BackupHistory{ID: "bad", Status: store.BackupStatusFailed, FinishedAt: now.Format(time.RFC3339)}

	res := majorUpgradeCheck(d, "17", []store.BackupHistory{failed, ok("old", 40*time.Hour), ok("new", 2*time.Hour)}, 24*time.Hour, now)
	if !res.Go || res.RestorePoint == nil || res.RestorePoint.BackupID != "new" || res.RestorePoint.AgeSeconds != 7200 {
		t.Fatalf("fresh backup must be go with the newest successful restore point: %+v", res)
	}
	if res := majorUpgradeCheck(d, "17", []store.BackupHistory{ok("old", 40*time.Hour)}, 24*time.Hour, now); res.Go || len(res.Reasons) != 1 {
		t.Fatalf("stale restore point must be no-go: %+v", res)
	}
	if res := majorUpgradeCheck(d, "17", []store.BackupHistory{failed}, 24*time.Hour, now); res.Go || res.RestorePoint != nil {
		t.Fatalf("no successful backup must be no-go: %+v", res)
	}
	if res := majorUpgradeCheck(d, "16", []store.BackupHistory{ok("new", time.Hour)}, 24*time.Hour, now); res.Go {
		t.Fatalf("an unchanged major must stay no-go: %+v", res)
	}
}
