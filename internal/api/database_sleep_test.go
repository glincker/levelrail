package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseSleepRoutes(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	app := store.DesiredService{Name: "web", Image: "nginx", Env: map[string]string{"URL": "postgres://db-main:5432/x"}}
	if err := db.SaveDesiredService(ctx, app); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, want int) databaseSleepResource {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, "/api/v1/databases/"+path, ""))
		if rec.Code != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body.String(), want)
		}
		var out databaseSleepResource
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	if got := call(http.MethodPost, "main/sleep/now", http.StatusConflict); len(got.Blockers) != 1 || got.Blockers[0].Code != "linked_apps_running" {
		t.Fatalf("refusal = %+v", got)
	}
	if err := db.UpdateServiceSuspended(ctx, "web", true); err != nil {
		t.Fatal(err)
	}
	if got := call(http.MethodPost, "main/sleep/now", http.StatusOK); !got.Sleeping || got.Stopped {
		t.Fatalf("sleep = %+v", got)
	}
	if got := call(http.MethodPost, "main/sleep/wake", http.StatusOK); got.Sleeping || got.Stopped {
		t.Fatalf("wake = %+v", got)
	}
	call(http.MethodPost, "main/sleep/now", http.StatusOK)
	call(http.MethodPost, "main/stop", http.StatusOK)
	if got := call(http.MethodGet, "main/sleep", http.StatusOK); got.Sleeping || !got.Stopped {
		t.Fatalf("stop over sleep = %+v", got)
	}
	call(http.MethodGet, "missing/sleep", http.StatusNotFound)
}
