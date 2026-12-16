package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImportConfigPlanTranslatesHerokuFiles(t *testing.T) {
	rt := &Router{}
	body := `{"files":{"Procfile":"web: node server.js\n","app.json":"{\"name\":\"blog\"}"},"stack":"blog","image_repo":"registry.example.com/blog"}`
	rec := httptest.NewRecorder()
	rt.handleImportConfigPlan(rec, httptest.NewRequest(http.MethodPost, "/api/v1/imports/config/plan", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"services":["web"]`) {
		t.Fatalf("web service missing: %s", rec.Body)
	}
}

func TestImportConfigPlanRejectsOtherFiles(t *testing.T) {
	rt := &Router{}
	rec := httptest.NewRecorder()
	rt.handleImportConfigPlan(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"files":{"vercel.json":"{}"}}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rec.Code)
	}
}
