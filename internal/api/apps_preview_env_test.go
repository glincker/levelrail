package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppPreviewEnvRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)

	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodPut, "/api/v1/apps/web/preview-env/API_KEY"},
		{http.MethodGet, "/api/v1/apps/web/preview-env-exclude"},
		{http.MethodDelete, "/api/v1/apps/web/preview-env/API_KEY"},
	})
}

func TestHandleSetAppPreviewEnvOverride_AppNotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/missing/preview-env/API_KEY", `{"value":"preview-value"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestHandleSetAppPreviewEnvOverride_Success(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-env/API_KEY", `{"value":"preview-value"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got["key"] != "API_KEY" || got["value"] != "preview-value" {
		t.Errorf("response = %+v, want key=API_KEY value=preview-value", got)
	}

	saved, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if saved.PreviewEnvOverrides["API_KEY"] != "preview-value" {
		t.Errorf("saved PreviewEnvOverrides = %+v", saved.PreviewEnvOverrides)
	}
}

func TestHandleClearAppPreviewEnvOverride_Success(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	value := "preview-value"
	if err := db.SetServicePreviewEnvOverride(context.Background(), "web", "API_KEY", &value); err != nil {
		t.Fatalf("seed: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web/preview-env/API_KEY", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}

	saved, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if _, ok := saved.PreviewEnvOverrides["API_KEY"]; ok {
		t.Errorf("saved PreviewEnvOverrides = %+v, want API_KEY cleared", saved.PreviewEnvOverrides)
	}
}

func TestHandleClearAppPreviewEnvOverride_AppNotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/missing/preview-env/API_KEY", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestHandleListAppPreviewEnvExcludes(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)

	do := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, ""))
		return rec
	}
	const base = "/api/v1/apps/web/preview-env-exclude"
	if rec := do(http.MethodGet, base); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"keys":[]}` {
		t.Fatalf("empty list = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPut, base+"/API_KEY"); rec.Code != http.StatusOK {
		t.Fatalf("exclude = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, base); strings.TrimSpace(rec.Body.String()) != `{"keys":["API_KEY"]}` {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, "/api/v1/apps/missing/preview-env-exclude"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing app = %d, want 404", rec.Code)
	}
}
