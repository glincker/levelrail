package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppStorageRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)

	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodPut, "/api/v1/apps/web/storage"},
		{http.MethodDelete, "/api/v1/apps/web/storage"},
	})
}

func TestHandleSetAppStorage_AppNotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "bkt_1", Name: "bucket", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatalf("seed backup target: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/missing/storage", `{"storage_target_id":"bkt_1"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestHandleSetAppStorage_UnknownTarget(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/storage", `{"storage_target_id":"bkt_missing"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleSetAppStorage_MissingStorageTargetID(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/storage", `{}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleSetAppStorage_Success(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "bkt_1", Name: "bucket", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatalf("seed backup target: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/storage", `{"storage_target_id":"bkt_1"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got appStorageResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.AppName != "web" || got.StorageTargetID != "bkt_1" {
		t.Errorf("response = %+v, want app_name=web storage_target_id=bkt_1", got)
	}

	saved, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if saved.StorageTargetID != "bkt_1" {
		t.Errorf("persisted StorageTargetID = %q, want bkt_1", saved.StorageTargetID)
	}
}

// TestHandleGetApp_SurfacesStorageTargetID checks handleGetApp returns storage_target_id, with no separate GET route.
func TestHandleGetApp_SurfacesStorageTargetID(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "bkt_1", Name: "bucket", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatalf("seed backup target: %v", err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/storage", `{"storage_target_id":"bkt_1"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("attach status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got appResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.StorageTargetID != "bkt_1" {
		t.Errorf("GET response StorageTargetID = %q, want bkt_1", got.StorageTargetID)
	}
}

func TestHandleClearAppStorage_AppNotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/missing/storage", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleClearAppStorage_Success(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "bkt_1", Name: "bucket", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatalf("seed backup target: %v", err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/storage", `{"storage_target_id":"bkt_1"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("attach status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web/storage", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}

	saved, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if saved.StorageTargetID != "" {
		t.Errorf("StorageTargetID = %q, want empty after clear", saved.StorageTargetID)
	}
}

func TestAppStorageRefusesABorrowedKey(t *testing.T) {
	t.Parallel()
	rt, db, mem := newConnectionTargetEnv(t)
	rt.SetStorage(StorageDeps{Options: db, Buckets: db, Clients: &objectstore.Resolver{Store: db, Secrets: mem}})
	seedWebAppForTest(t, db)
	root := testAdminTokenFor(t, db)

	rec := bindingsDo(t, rt, http.MethodPost, "/api/v1/backup-targets", root, awsFromProd)
	var target backupTargetResource
	bindingsMust(t, json.Unmarshal(rec.Body.Bytes(), &target))
	rec = bindingsDo(t, rt, http.MethodPost, "/api/v1/storage/buckets", root, `{"name":"uploads","target_id":"`+target.ID+`"}`)
	var bucket storageBucketResource
	bindingsMust(t, json.Unmarshal(rec.Body.Bytes(), &bucket))
	if target.ID == "" || rec.Code != http.StatusCreated {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body.String())
	}

	for name, tc := range map[string]struct{ method, path, body string }{
		"attach destination":    {http.MethodPut, "/api/v1/apps/web/storage", `{"storage_target_id":"` + target.ID + `"}`},
		"bind bucket":           {http.MethodPut, "/api/v1/apps/web/buckets/" + bucket.ID, `{}`},
		"create a bound bucket": {http.MethodPost, "/api/v1/storage/buckets", `{"name":"media","app_name":"web","target_id":"` + target.ID + `"}`},
	} {
		rec := bindingsDo(t, rt, tc.method, tc.path, root, tc.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "saved connection") {
			t.Errorf("%s = %d %s, want 400", name, rec.Code, rec.Body.String())
		}
	}
	svc, err := db.GetDesiredService(context.Background(), "web")
	bindingsMust(t, err)
	bound, err := db.ListStorageBucketBindings(context.Background(), "web")
	bindingsMust(t, err)
	if svc.StorageTargetID != "" || len(bound) != 0 {
		t.Errorf("a refused attach was saved: target %q, %d buckets", svc.StorageTargetID, len(bound))
	}
}
