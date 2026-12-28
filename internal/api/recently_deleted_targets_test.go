package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func restoreTargetsRequest(t *testing.T) (*store.DB, func(method, target, confirm string) *httptest.ResponseRecorder) {
	t.Helper()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	return db, func(method, target, confirm string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, `{"confirm":"`+confirm+`"}`))
		return rec
	}
}

func mustSeed(t *testing.T, errs ...error) {
	t.Helper()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
}

func TestRecentlyDeleted_RestoreDatabaseKeepsEnvironmentAndSchedules(t *testing.T) {
	t.Parallel()
	db, do := restoreTargetsRequest(t)
	ctx := context.Background()
	mustSeed(t,
		db.SaveProject(ctx, store.Project{ID: "proj_r", Name: "r"}),
		db.SaveEnvironment(ctx, store.Environment{ID: "env_r", ProjectID: "proj_r", Name: "prod", Protected: true}),
		db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16"}),
		db.SetDatabaseEnvironment(ctx, "pg", "env_r"),
		db.SetDatabasePITR(ctx, "pg", true, "2026-01-01T00:00:00Z"),
		db.SetDatabasePooler(ctx, "pg", true),
		db.SetDatabasePoolerTuning(ctx, "pg", 7, 70),
		db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bt_r", Name: "r", Provider: "s3", Bucket: "b"}),
		db.SetDatabaseBaseBackupSchedule(ctx, "pg", "0 3 * * *", "bt_r"),
		db.SetDatabaseBackupPaused(ctx, "pg", true),
	)
	if rec := do(http.MethodDelete, "/api/v1/databases/pg", "pg"); rec.Code >= http.StatusBadRequest {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	mustSeed(t, db.DeleteBackupTarget(ctx, "bt_r"))
	if rec := do(http.MethodPost, "/api/v1/recently-deleted/database/pg/restore", "pg"); rec.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetDesiredDatabase(ctx, "pg")
	if err != nil || !got.PITREnabled || got.BaseBackupSchedule != "0 3 * * *" || !got.PoolerEnabled || !got.BackupPaused ||
		got.BaseBackupTargetID != "" || got.PoolerPoolSize != 7 || got.PoolerMaxClientConn != 70 {
		t.Fatalf("restored = %+v, err = %v", got, err)
	}
	ref, err := db.EnvironmentOfDatabase(ctx, "pg")
	if err != nil || ref == nil || ref.ID != "env_r" {
		t.Fatalf("environment = %+v, err = %v", ref, err)
	}
}

func TestRecentlyDeleted_RestoreAppAfterProjectDeleted(t *testing.T) {
	t.Parallel()
	db, do := restoreTargetsRequest(t)
	ctx := context.Background()
	mustSeed(t,
		db.SaveProject(ctx, store.Project{ID: "proj_g", Name: "g"}),
		db.SaveEnvironment(ctx, store.Environment{ID: "env_g", ProjectID: "proj_g", Name: "staging"}),
		db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}),
		db.UpdateServiceProject(ctx, "web", "proj_g"),
		db.SetServiceEnvironment(ctx, "web", "env_g"),
	)
	if rec := do(http.MethodDelete, "/api/v1/apps/web", "web"); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	mustSeed(t, db.DeleteProject(ctx, "proj_g"))
	if rec := do(http.MethodPost, "/api/v1/recently-deleted/app/web/restore", "web"); rec.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetDesiredService(ctx, "web")
	if err != nil || got.ProjectID != "" || got.EnvironmentID != "" {
		t.Fatalf("restored = %+v, err = %v", got, err)
	}
}

func TestRecentlyDeleted_RestoreOnRemovedServerRefused(t *testing.T) {
	t.Parallel()
	db, do := restoreTargetsRequest(t)
	ctx := context.Background()
	mustSeed(t,
		db.SaveNode(ctx, store.Node{ID: "node_r", Name: "box", Status: store.NodeStatusOnline}),
		db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}),
		db.UpdateServiceNode(ctx, "web", "node_r"),
	)
	if rec := do(http.MethodDelete, "/api/v1/apps/web", "web"); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	mustSeed(t, db.DeleteNode(ctx, "node_r"))
	if rec := do(http.MethodPost, "/api/v1/recently-deleted/app/web/restore", "web"); rec.Code != http.StatusConflict {
		t.Fatalf("restore = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if _, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, "web"); err != nil {
		t.Fatalf("undo entry: %v", err)
	}
}

// swapOnRead runs swap when the handler reads the body, after its access checks started.
type swapOnRead struct {
	io.Reader
	swap func()
}

func (s *swapOnRead) Read(p []byte) (int, error) {
	if s.swap != nil {
		s.swap()
		s.swap = nil
	}
	return s.Reader.Read(p)
}

func TestRecentlyDeleted_RestoreRefusesNewerDelete(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	entry := store.RecentlyDeleted{Kind: store.RecentlyDeletedDatabase, Name: "pg", Snapshot: `{"Name":"pg","Engine":"postgres","Version":"16"}`, DeletedAt: time.Now().Add(-time.Minute)}
	mustSeed(t, db.AddRecentlyDeleted(ctx, entry))
	req := authedRequest(t, cookie, http.MethodPost, "/api/v1/recently-deleted/database/pg/restore", `{"confirm":"pg"}`)
	req.Body = io.NopCloser(&swapOnRead{Reader: strings.NewReader(`{"confirm":"pg"}`), swap: func() {
		entry.DeletedAt = time.Now()
		mustSeed(t, db.AddRecentlyDeleted(ctx, entry))
	}})
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("restore = %d %s, want 409", rec.Code, rec.Body.String())
	}
}

func TestRecentlyDeleted_ListHidesOtherTeamsDatabases(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	ctx := context.Background()
	mustSeed(t, f.db.AddRecentlyDeleted(ctx, store.RecentlyDeleted{Kind: store.RecentlyDeletedDatabase, Name: "gone-b", Snapshot: `{"Name":"gone-b","ProjectID":"` + projB + `"}`}))
	u, err := f.rt.createLocalUserInTeam(ctx, "dev@default.test", "", teamMatrixPassword, store.TeamRoleAbilities(store.TeamRoleDeveloper), store.DefaultTeamID, store.TeamRoleDeveloper)
	mustSeed(t, err)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, f.rt, u.ID), http.MethodGet, "/api/v1/recently-deleted", ""))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "gone-b") {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
}
