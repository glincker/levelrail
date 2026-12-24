package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseLinks_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/databases/main/links"},
		{http.MethodPost, "/api/v1/databases/main/links"},
		{http.MethodPost, "/api/v1/apps/web/env/scan"},
	})
}

func TestDatabaseLinks_ConnectThenList(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres}); err != nil {
		t.Fatalf("seed database: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/links", `{"app":"web"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("connect status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/databases/main/links", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Links []databaseLink `json:"links"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Links) != 1 || body.Links[0].App != "web" || body.Links[0].EnvVar == "" {
		t.Fatalf("links = %+v, want one link for web", body.Links)
	}
}

func TestDatabaseLinks_ConnectUnknownApp(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/links", `{"app":"ghost"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404, body = %s", rec.Code, rec.Body.String())
	}
}

func TestDatabaseLinks_ReplaceMovesOnlyTheLinkShown(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	ctx := context.Background()
	for name, engine := range map[string]string{"main": store.EnginePostgres, "restored": store.EnginePostgres, "cache": store.EngineRedis} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: engine}); err != nil {
			t.Fatalf("seed database %s: %v", name, err)
		}
	}
	if err := db.SetServiceDatabaseEnvVar(ctx, "web", "DATABASE_URL", &store.DatabaseEnvRef{Database: "main", Field: "url"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceDatabaseAttachment(ctx, "web", &store.DatabaseAttachment{DatabaseName: "main", EnvVar: "OLD_URL", Field: "url"}); err != nil {
		t.Fatal(err)
	}
	state := func() (conn, att string) {
		svc, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		return svc.DatabaseEnv["DATABASE_URL"].Database, svc.DatabaseAttachment.DatabaseName
	}
	steps := []struct {
		name, to, body    string
		want              int
		wantConn, wantAtt string
	}{
		{"other engine", "cache", `{"app":"web","env_var":"DATABASE_URL","field":"url","replaces":"main"}`, http.StatusBadRequest, "main", "main"},
		{"variable missing", "restored", `{"app":"web","replaces":"main"}`, http.StatusBadRequest, "main", "main"},
		{"other field than shown", "restored", `{"app":"web","env_var":"DATABASE_URL","field":"host","replaces":"main"}`, http.StatusConflict, "main", "main"},
		{"connection", "restored", `{"app":"web","env_var":"DATABASE_URL","field":"url","replaces":"main"}`, http.StatusOK, "restored", "main"},
		{"already moved", "restored", `{"app":"web","env_var":"DATABASE_URL","field":"url","replaces":"main"}`, http.StatusConflict, "restored", "main"},
		{"attachment", "restored", `{"app":"web","env_var":"OLD_URL","field":"url","replaces":"main"}`, http.StatusOK, "restored", "restored"},
		{"way back", "main", `{"app":"web","env_var":"DATABASE_URL","field":"url","replaces":"restored"}`, http.StatusOK, "main", "restored"},
	}
	for _, s := range steps {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/"+s.to+"/links", s.body))
		if rec.Code != s.want {
			t.Fatalf("%s: status = %d, want %d, body = %s", s.name, rec.Code, s.want, rec.Body.String())
		}
		if conn, att := state(); conn != s.wantConn || att != s.wantAtt {
			t.Fatalf("%s: connection = %q, attachment = %q, want %q and %q", s.name, conn, att, s.wantConn, s.wantAtt)
		}
	}
}

func TestDatabaseLinks_ReplaceNeedsWriteOnBothDatabases(t *testing.T) {
	rt, db := newTestRouter(t)
	bootstrapTestAdmin(t, db)
	seedWebAppForTest(t, db)
	ctx := context.Background()
	for _, name := range []string{"main", "restored"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetServiceDatabaseEnvVar(ctx, "web", "DATABASE_URL", &store.DatabaseEnvRef{Database: "main", Field: "url"}); err != nil {
		t.Fatal(err)
	}
	writer := storeUserWithAbilitiesForTest(t, db, "writer@example.com", []string{AbilityRead, AbilityWrite})
	cookie := sessionCookieForTest(t, rt, writer.ID)
	move := func() (code int, database string) {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/restored/links", `{"app":"web","env_var":"DATABASE_URL","field":"url","replaces":"main"}`))
		svc, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		return rec.Code, svc.DatabaseEnv["DATABASE_URL"].Database
	}
	attachTestPolicy(t, db, "main-read-only", "Deny", AbilityWrite, "database:main", store.PrincipalTypeUser, writer.ID)
	if code, got := move(); code != http.StatusForbidden || got != "main" {
		t.Fatalf("read-only source: status = %d, database = %q, want 403 and main", code, got)
	}
}

func TestGetDatabase_InstanceIDChangesOnRecreate(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	read := func() string {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres}); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/databases/main", ""))
		var res databaseResource
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res.InstanceID
	}
	first := read()
	if err := db.DeleteDesiredDatabase(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if second := read(); first == "" || second == "" || first == second {
		t.Fatalf("instance ids = %q and %q, want two different ones", first, second)
	}
}
