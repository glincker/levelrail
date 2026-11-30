package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/catalog"
)

func TestHandleListServiceTemplates(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/service-templates", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got []serviceTemplateListItem
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != len(availableTemplates()) {
		t.Fatalf("got %d templates, want %d", len(got), len(availableTemplates()))
	}
	for _, item := range got {
		if item.ID == "" || item.Name == "" || item.Slogan == "" || item.Category == "" || item.DocumentationURL == "" {
			t.Errorf("template %+v has an empty required field", item)
		}
	}

	body := rec.Body.String()
	if strings.Contains(body, `"compose"`) {
		t.Error("list response contains a compose field, want it omitted from the list shape")
	}
}

func TestServiceTemplatesListRoute_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/service-templates", nil)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d for an unauthenticated request", rec.Code, http.StatusUnauthorized)
	}
}

func TestHandleGetServiceTemplate(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	want := catalog.Templates()[0]
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/service-templates/"+want.ID, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got serviceTemplateDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ID != want.ID {
		t.Errorf("ID = %q, want %q", got.ID, want.ID)
	}
	if got.Compose != want.Compose {
		t.Errorf("Compose does not match the catalog entry for %q", want.ID)
	}
}

func TestHandleGetServiceTemplate_RecommendedMemoryBytes(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	var want catalog.Template
	for _, tpl := range catalog.Templates() {
		if tpl.RecommendedMemoryBytes > 0 {
			want = tpl
			break
		}
	}
	if want.ID == "" {
		t.Fatal("no catalog template declares a RecommendedMemoryBytes to test against")
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/service-templates/"+want.ID, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got serviceTemplateDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.RecommendedMemoryBytes != want.RecommendedMemoryBytes {
		t.Errorf("RecommendedMemoryBytes = %d, want %d", got.RecommendedMemoryBytes, want.RecommendedMemoryBytes)
	}

	listRec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(listRec, authedRequest(t, cookie, http.MethodGet, "/api/v1/service-templates", ""))
	var list []serviceTemplateListItem
	if err := json.Unmarshal(listRec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	found := false
	for _, item := range list {
		if item.ID == want.ID {
			found = true
			if item.RecommendedMemoryBytes != want.RecommendedMemoryBytes {
				t.Errorf("list item RecommendedMemoryBytes = %d, want %d", item.RecommendedMemoryBytes, want.RecommendedMemoryBytes)
			}
		}
	}
	if !found {
		t.Fatalf("template %q not present in list response", want.ID)
	}
}

func TestHandleGetServiceTemplate_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/service-templates/does-not-exist", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d, body = %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestServiceTemplateDetailRoute_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/service-templates/n8n", nil)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d for an unauthenticated request", rec.Code, http.StatusUnauthorized)
	}
}

func TestHandleGetServiceTemplate_Description(t *testing.T) {
	var want catalog.Template
	for _, tpl := range catalog.Templates() {
		if tpl.Manifest != nil && tpl.Description != "" {
			want = tpl
			break
		}
	}
	if want.ID == "" {
		t.Fatal("no manifest template with a description")
	}
	if want.Description != want.Slogan {
		t.Fatalf("manifest description %q should keep matching slogan %q", want.Description, want.Slogan)
	}

	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/service-templates/"+want.ID, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Slogan      string `json:"slogan"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Description != want.Description || got.Slogan != want.Slogan {
		t.Errorf("got slogan %q description %q", got.Slogan, got.Description)
	}
}
