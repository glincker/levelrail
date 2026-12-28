package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func parkDatabaseUndo(t *testing.T, db *store.DB, snap databaseUndoSnapshot) {
	t.Helper()
	b, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	e := store.RecentlyDeleted{Kind: store.RecentlyDeletedDatabase, Name: snap.Name, Snapshot: string(b)}
	if err := db.AddRecentlyDeleted(context.Background(), e); err != nil {
		t.Fatal(err)
	}
}

func restoreDatabaseAs(t *testing.T, rt *Router, c *http.Cookie, name string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/recently-deleted/database/"+name+"/restore", strings.NewReader(`{"confirm":"`+name+`"}`))
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func defaultTeamDeveloper(t *testing.T, f *teamFixture) *http.Cookie {
	t.Helper()
	u, err := f.rt.createLocalUserInTeam(context.Background(), "dev@default.test", "", teamMatrixPassword,
		store.TeamRoleAbilities(store.TeamRoleDeveloper), store.DefaultTeamID, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	return sessionCookieForTest(t, f.rt, u.ID)
}

func undoDatabase(name, projectID, envID string) databaseUndoSnapshot {
	return databaseUndoSnapshot{
		DesiredDatabase: store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16", ProjectID: projectID},
		EnvironmentID:   envID,
	}
}

func TestRestoreDeletedDatabase_OtherTeamDeveloperRefused(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	parkDatabaseUndo(t, f.db, undoDatabase("pg-other", projB, envB))
	rec := restoreDatabaseAs(t, f.rt, f.cookies[store.TeamRoleDeveloper], "pg-other")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("other team restore = %d, want 403", rec.Code)
	}
	if _, err := f.db.GetDesiredDatabase(context.Background(), "pg-other"); err == nil {
		t.Fatal("refused restore must not create the database")
	}
}

func TestRestoreDeletedDatabase_ProtectedEnvironmentRefused(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	ctx := context.Background()
	if err := f.db.SaveProject(ctx, store.Project{ID: "proj_def", Name: "proj_def", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SaveEnvironment(ctx, store.Environment{ID: "env_def", ProjectID: "proj_def", Name: "production", Protected: true, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	parkDatabaseUndo(t, f.db, undoDatabase("pg-prot", "proj_def", "env_def"))
	rec := restoreDatabaseAs(t, f.rt, defaultTeamDeveloper(t, f), "pg-prot")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "protected") {
		t.Fatalf("developer restore into protected env = %d %s, want 403", rec.Code, rec.Body.String())
	}
	if _, err := f.db.GetDesiredDatabase(ctx, "pg-prot"); err == nil {
		t.Fatal("refused restore must not create the database")
	}
}

func TestRestoreDeletedDatabase_DeletedProject(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	ctx := context.Background()
	parkDatabaseUndo(t, f.db, undoDatabase("pg-orphan", "proj_gone", ""))
	// The owning team can no longer be known, so only a root admin may restore it.
	if rec := restoreDatabaseAs(t, f.rt, defaultTeamDeveloper(t, f), "pg-orphan"); rec.Code != http.StatusNotFound {
		t.Fatalf("developer restore = %d, want 404", rec.Code)
	}
	rec := restoreDatabaseAs(t, f.rt, loginTestSession(t, f.rt, f.db), "pg-orphan")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin restore = %d %s", rec.Code, rec.Body.String())
	}
	d, err := f.db.GetDesiredDatabase(ctx, "pg-orphan")
	if err != nil || d.ProjectID != "" {
		t.Fatalf("restored database = %+v, %v, want no project", d, err)
	}
}

// failEnvReadStore fails the database environment read while every other call hits the real store.
type failEnvReadStore struct{ *store.DB }

func (failEnvReadStore) EnvironmentOfDatabase(context.Context, string) (*store.EnvironmentRef, error) {
	return nil, errors.New("environment read failed")
}

func TestDeleteDatabase_EnvironmentReadFailureRefusesDelete(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	rt.environments = failEnvReadStore{db}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/databases/pg", ""))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("delete = %d, want 500", rec.Code)
	}
	if _, err := db.GetDesiredDatabase(ctx, "pg"); err != nil {
		t.Fatalf("database removed without its environment recorded: %v", err)
	}
	if _, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedDatabase, "pg"); !errors.Is(err, store.ErrRecentlyDeletedNotFound) {
		t.Fatalf("undo row err = %v, want not found", err)
	}
}
