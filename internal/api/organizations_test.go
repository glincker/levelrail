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

func TestOrganizationsRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)

	routes := []struct {
		method string
		target string
	}{
		{http.MethodGet, "/api/v1/organizations"},
		{http.MethodPost, "/api/v1/organizations"},
		{http.MethodGet, "/api/v1/organizations/org_1"},
		{http.MethodDelete, "/api/v1/organizations/org_1"},
		{http.MethodPut, "/api/v1/projects/proj_1/organization"},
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

func TestHandleCreateOrganization(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/organizations", `{"name":"acme"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var got organizationResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Name != "acme" || got.ID == "" || got.CreatedAt == "" {
		t.Errorf("response = %+v, want a real id, name acme, non-empty created_at", got)
	}
}

func TestHandleCreateOrganization_MissingName_Rejected(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/organizations", `{}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestHandleListOrganizations(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveOrganization(ctx, store.Organization{ID: "org_a", Name: "a", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/organizations", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var got []organizationResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2 (the seeded one plus the default team)", len(got))
	}
}

func TestHandleGetOrganization_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/organizations/ghost", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleDeleteOrganization_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/organizations/ghost", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleSetProjectOrganization_Success(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := db.SaveOrganization(ctx, store.Organization{ID: "org_1", Name: "acme", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed org: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/projects/proj_1/organization", `{"org_id":"org_1"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got projectResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.OrgID != "org_1" {
		t.Errorf("OrgID = %q, want org_1", got.OrgID)
	}
}

func TestHandleSetProjectOrganization_UnknownOrg_Rejected(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/projects/proj_1/organization", `{"org_id":"ghost"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleSetProjectOrganization_UnknownProject_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/projects/ghost/organization", `{"org_id":""}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestOrganizationDesign_CreatePatchPresets(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	rec := do(http.MethodPost, "/api/v1/organizations", `{"name":"acme","banner":"ocean","accent":"teal"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	var got organizationResource
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Banner != "ocean" || got.Accent != "teal" {
		t.Errorf("created = %+v", got)
	}
	if rec := do(http.MethodPost, "/api/v1/organizations", `{"name":"x","banner":"neon"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "org_banner_invalid") {
		t.Errorf("bad banner = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPatch, "/api/v1/organizations/"+got.ID, `{"accent":"neon"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "org_accent_invalid") {
		t.Errorf("bad accent = %d %s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodPatch, "/api/v1/organizations/"+got.ID, `{"banner":"ember"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"banner":"ember"`) {
		t.Errorf("patch = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, "/api/v1/organizations/presets", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "banner_presets") {
		t.Errorf("presets = %d %s", rec.Code, rec.Body.String())
	}
}
