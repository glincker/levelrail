package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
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
	for _, path := range []string{"/api/v1/databases", "/api/v1/databases/main"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		if body := rec.Body.String(); !strings.Contains(body, `"sleeping":true`) {
			t.Fatalf("%s lacks sleeping: %s", path, body)
		}
	}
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

func TestDatabaseSleepEndsOnOtherStops(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "one", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateDatabaseProject(ctx, "main", "p1"); err != nil {
		t.Fatal(err)
	}
	call := func(path, body string, want int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/"+path, body))
		if rec.Code != want {
			t.Fatalf("%s = %d %s, want %d", path, rec.Code, rec.Body.String(), want)
		}
		return rec.Body.String()
	}
	for path, stop := range map[string]struct {
		body string
		code int
	}{
		"projects/p1/stop": {"", http.StatusOK},
		"databases/bulk":   {`{"action":"stop","names":["main"],"confirm_count":1}`, http.StatusMultiStatus},
	} {
		call("databases/main/start", "", http.StatusOK)
		call("databases/main/sleep/now", "", http.StatusOK)
		out := call(path, stop.body, stop.code)
		if strings.Contains(out, dbSkipStopped) {
			t.Fatalf("%s skipped a sleeping database: %s", path, out)
		}
		d, err := db.GetDesiredDatabase(ctx, "main")
		if err != nil || !d.Suspended {
			t.Fatalf("%s: database = %+v, %v", path, d, err)
		}
		if mark, err := db.GetDatabaseSleep(ctx, "main"); err != nil || mark.Sleeping {
			t.Fatalf("%s left the sleep mark: %+v, %v", path, mark, err)
		}
		call("databases/main/sleep/wake", "", http.StatusOK)
		if d, err = db.GetDesiredDatabase(ctx, "main"); err != nil || !d.Suspended {
			t.Fatalf("%s: wake started a stopped database: %+v, %v", path, d, err)
		}
	}
}

func TestDatabaseSleepSerializesManualStopStart(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, body string }{
		{"databases/main/stop", ""},
		{"databases/main/start", ""},
		{"databases/bulk", `{"action":"stop","names":["main"],"confirm_count":1}`},
	} {
		unlock := dbsleep.Lock("main")
		done := make(chan struct{})
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/"+c.path, c.body)
		go func() {
			defer close(done)
			rt.Handler().ServeHTTP(httptest.NewRecorder(), req)
		}()
		select {
		case <-done:
			t.Errorf("%s did not wait for the database lock", c.path)
		case <-time.After(200 * time.Millisecond):
		}
		unlock()
		<-done
	}
}

func TestDatabaseSleepHeldDatabaseRefusesImport(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	release, free := backup.TryMarkImport(backup.DatabaseBusyKey("main"))
	if !free {
		t.Fatal("database already held")
	}
	defer release()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/sleep/now", ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), dbsleep.CodeImportRunning) {
		t.Fatalf("sleep of held database = %d %s", rec.Code, rec.Body.String())
	}
}

func TestDatabaseSleepBlockersHideUnseenApps(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	bootstrapTestAdmin(t, db)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"shown-web", "secret-api"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx", Env: map[string]string{"URL": "postgres://db-main/x"}}); err != nil {
			t.Fatal(err)
		}
	}
	user := storeUserWithAbilitiesForTest(t, db, "u@example.com", []string{AbilityRead, AbilityDeploy, AbilityWriteSensitive})
	attachTestPolicy(t, db, "deny-secret-api", "Deny", AbilityRead, resourcePrefixApp+"secret-api", store.PrincipalTypeUser, user.ID)
	cookie := sessionCookieForTest(t, rt, user.ID)
	for _, c := range []struct {
		method, path string
		code         int
	}{
		{http.MethodGet, "sleep", http.StatusOK},
		{http.MethodPost, "sleep/now", http.StatusConflict},
		{http.MethodPost, "sleep/wake", http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, c.method, "/api/v1/databases/main/"+c.path, ""))
		out := rec.Body.String()
		if rec.Code != c.code || strings.Contains(out, "secret-api") || !strings.Contains(out, "shown-web and 1 you cannot view") {
			t.Errorf("%s = %d %s", c.path, rec.Code, out)
		}
	}
}
