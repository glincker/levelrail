package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestHandleStopDatabase_Success(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/stop", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if !got.Suspended {
		t.Error("Suspended = false, want true after POST .../stop")
	}
}

func TestHandleStopDatabase_UnknownDatabase_NotFound(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/nonexistent/stop", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleStartDatabase_Success(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	if err := db.UpdateDatabaseSuspended(ctx, "main", true); err != nil {
		t.Fatalf("seed suspended: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/start", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.Suspended {
		t.Error("Suspended = true, want false after POST .../start")
	}
}

// A restore cut off after the wipe leaves an empty or partial volume that must not be started.
func TestHandleStartDatabase_HeldByRestore(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	for _, err := range []error{
		db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}),
		db.UpdateDatabaseSuspended(ctx, "main", true),
		db.StartPITRRestoreHistory(ctx, store.PITRRestoreHistory{ID: "p1", DatabaseName: "main", StartedAt: "2027-01-01T10:00:00Z"}),
		db.HoldPITRRestore(ctx, "p1", "db-main-data", "db-main-data-safety-1"),
		db.FinishPITRRestoreHistory(ctx, "p1", store.BackupStatusFailed, "restart", "2027-01-01T10:01:00Z"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/start", ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "db-main-data-safety-1") {
		t.Errorf("start = %d %s, want 409 naming the copy", rec.Code, rec.Body.String())
	}
	_, resp := dbBulkCall(t, rt, cookie, `{"action":"start","names":["main"]}`)
	if dbBulkStatuses(resp)["main"] != bulkStatusSkipped || !strings.Contains(resp.Results[0].Message, "db-main-data-safety-1") {
		t.Errorf("bulk start = %+v, want skipped naming the copy", resp.Results)
	}
	if !isSuspended(t, db, "main") {
		t.Error("the database was started on incomplete data")
	}
}

func TestHandleStartDatabase_UnknownDatabase_NotFound(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/nonexistent/start", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// TestHandleStopDatabase_PlainWriteToken_Forbidden checks stop and start need the AbilityWriteSensitive tier.
func TestHandleStopDatabase_PlainWriteToken_Forbidden(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	const plaintext = "write-scoped-token-db-stop" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_write_db_stop", Name: "writer", TokenHash: hashToken(plaintext), Abilities: []string{AbilityWrite}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/databases/main/stop", strings.NewReader(""))
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestStopStartDatabaseRoutes_RequireAuth(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)

	for _, path := range []string{"/api/v1/databases/main/stop", "/api/v1/databases/main/start"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want %d", path, rec.Code, http.StatusUnauthorized)
		}
	}
}
