package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dbsleep"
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

func TestDatabaseSleepAuthzMatchesStop(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	deployer := storeUserWithAbilitiesForTest(t, db, "deploy@example.com", []string{AbilityRead, AbilityDeploy})
	operator := storeUserWithAbilitiesForTest(t, db, "operate@example.com", []string{AbilityRead, AbilityDeploy, AbilityWriteSensitive})
	agent := mintAgent(t, rt, "agent", []string{AbilityRead, AbilityDeploy}, agentIdentity{Name: "bot"})
	call := func(req *http.Request, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d %s, want %d", req.Method, req.URL.Path, rec.Code, rec.Body.String(), want)
		}
	}
	as := func(userID, path string, want int) {
		t.Helper()
		call(authedRequest(t, sessionCookieForTest(t, rt, userID), http.MethodPost, "/api/v1/databases/main/"+path, ""), want)
	}
	as(deployer.ID, "sleep/now", http.StatusForbidden)
	call(bearerRequest(http.MethodPost, "/api/v1/databases/main/sleep/now", "", agent), http.StatusForbidden)
	as(operator.ID, "sleep/now", http.StatusOK)
	as(deployer.ID, "sleep/wake", http.StatusOK)

	// A database stopped by hand is not asleep, so wake leaves it stopped.
	as(operator.ID, "stop", http.StatusOK)
	as(deployer.ID, "sleep/wake", http.StatusOK)
	if d, err := db.GetDesiredDatabase(ctx, "main"); err != nil || !d.Suspended {
		t.Fatalf("wake started a stopped database: %+v, %v", d, err)
	}
}

func TestDatabaseSleepRefusesProtectedEnvironment(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseEnvironment(ctx, "main", "env_production"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/sleep/now", ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), dbsleep.CodeProtected) {
		t.Fatalf("sleep in protected environment = %d %s", rec.Code, rec.Body.String())
	}
	if d, err := db.GetDesiredDatabase(ctx, "main"); err != nil || d.Suspended {
		t.Fatalf("protected database was stopped: %+v, %v", d, err)
	}
}
