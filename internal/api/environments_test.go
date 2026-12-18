package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestEnvironmentsRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)

	routes := []struct {
		method string
		target string
	}{
		{http.MethodGet, "/api/v1/projects/proj_1/environments"},
		{http.MethodPost, "/api/v1/projects/proj_1/environments"},
		{http.MethodPatch, "/api/v1/environments/env_1"},
		{http.MethodDelete, "/api/v1/environments/env_1"},
		{http.MethodPut, "/api/v1/apps/web/environment"},
		{http.MethodGet, "/api/v1/environments/env_1/env"},
		{http.MethodPut, "/api/v1/environments/env_1/env"},
	}
	for _, r := range routes {
		t.Run(r.method+" "+r.target, func(t *testing.T) {
			req := httptest.NewRequest(r.method, r.target, nil)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
			}
		})
	}
}

func TestHandleCreateEnvironment(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/environments", `{"name":"staging"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var got environmentResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Name != "staging" || got.ProjectID != "proj_1" || got.ID == "" {
		t.Errorf("response = %+v, want name=staging project_id=proj_1 and a real id", got)
	}
	if got.Protected {
		t.Errorf("Protected = true, want false (not set in request)")
	}
}

func TestHandleCreateEnvironment_Protected(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/environments", `{"name":"production","protected":true}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var got environmentResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.Protected {
		t.Errorf("Protected = false, want true")
	}
}

func TestHandleUpdateEnvironment(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_1", ProjectID: "proj_1", Name: "production", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed env: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPatch, "/api/v1/environments/env_1", `{"protected":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got environmentResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.Protected {
		t.Errorf("Protected = false, want true")
	}

	env, err := db.GetEnvironment(ctx, "env_1")
	if err != nil {
		t.Fatalf("GetEnvironment() error = %v", err)
	}
	if !env.Protected {
		t.Errorf("stored Protected = false, want true")
	}
}

func TestHandleUpdateEnvironment_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPatch, "/api/v1/environments/ghost", `{"protected":true}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleCreateEnvironment_UnknownProject_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/ghost/environments", `{"name":"staging"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleCreateEnvironment_MissingName_Rejected(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/environments", `{}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestHandleListEnvironments(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_1", ProjectID: "proj_1", Name: "staging", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed env: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/projects/proj_1/environments", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var got []environmentResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 || got[0].ID != "env_1" {
		t.Fatalf("got = %+v, want one environment env_1", got)
	}
}

func TestHandleDeleteEnvironment_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/environments/ghost", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleSetAppEnvironment_Success(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_1", ProjectID: "proj_1", Name: "staging", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed env: %v", err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatalf("seed app: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/environment", `{"environment_id":"env_1"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got appResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.EnvironmentID != "env_1" {
		t.Errorf("EnvironmentID = %q, want env_1", got.EnvironmentID)
	}
}

func TestHandleSetAppEnvironment_EmptyClearsAssignment(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_1", ProjectID: "proj_1", Name: "staging", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed env: %v", err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatalf("seed app: %v", err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_1"); err != nil {
		t.Fatalf("seed assignment: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/environment", `{"environment_id":""}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if svc.EnvironmentID != "" {
		t.Errorf("stored EnvironmentID = %q, want empty (cleared)", svc.EnvironmentID)
	}
}

func TestHandleSetAppEnvironment_UnknownEnvironment_Rejected(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatalf("seed app: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/environment", `{"environment_id":"ghost"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleSetAppEnvironment_UnknownApp_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/ghost/environment", `{"environment_id":""}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// A writer that cannot see a project gets the same 404 as for a missing one,
// and nothing is written into the hidden project.
func TestProjectEnvironments_HiddenProjectAnswersNotFound(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	countEnvs := func(proj string) int {
		t.Helper()
		envs, err := f.db.ListEnvironmentsByProject(ctx, proj)
		if err != nil {
			t.Fatal(err)
		}
		return len(envs)
	}
	before := countEnvs(projB)
	dev := withCookie(f.cookies[store.TeamRoleDeveloper])
	if code, body := teamDo(t, f.rt, http.MethodPost, "/api/v1/projects/"+projB+"/environments", `{"name":"sneaky"}`, dev); code != http.StatusNotFound {
		t.Fatalf("other team create = %d %s, want 404", code, body)
	}
	if got := countEnvs(projB); got != before {
		t.Fatalf("other team project environments = %d, want %d", got, before)
	}
	if code, _ := teamDo(t, f.rt, http.MethodPost, "/api/v1/projects/"+projA+"/environments", `{"name":"staging"}`, withCookie(f.cookies[store.TeamRoleOwner])); code != http.StatusCreated {
		t.Fatalf("own team create = %d, want 201", code)
	}

	denied := storeUserWithAbilitiesForTest(t, f.db, "denied-writer@example.com", []string{AbilityRead, AbilityWrite})
	attachTestPolicy(t, f.db, "deny-proj-a", "Deny", "*", "project:"+projA, store.PrincipalTypeUser, denied.ID)
	cookie := withCookie(sessionCookieForTest(t, f.rt, denied.ID))
	beforeA := countEnvs(projA)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/projects/" + projA + "/environments", `{"name":"sneaky"}`},
		{http.MethodGet, "/api/v1/projects/" + projA + "/environments", ""},
		{http.MethodGet, "/api/v1/projects/proj_missing/environments", ""},
	} {
		if code, body := teamDo(t, f.rt, c.method, c.path, c.body, cookie); code != http.StatusNotFound || !strings.Contains(body, "project not found") {
			t.Fatalf("%s %s = %d %s, want 404 project not found", c.method, c.path, code, body)
		}
	}
	if got := countEnvs(projA); got != beforeA {
		t.Fatalf("denied project environments = %d, want %d", got, beforeA)
	}
}
