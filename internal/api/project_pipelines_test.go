package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestProjectPipelineSaveApplyAndGraph(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	seedScheduledTaskApp(t, db, "web")
	seedScheduledTaskApp(t, db, "other")
	if err := db.UpdateServiceProject(ctx, "web", "p1"); err != nil {
		t.Fatal(err)
	}
	h := rt.Handler()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}

	if rec := do(http.MethodPut, "/api/v1/projects/p1/pipelines/ci", jsonBody(t, map[string]string{"yaml": "version: 1\njobs:\n  t:\n    steps:\n      - run: x\n"})); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid yaml: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPut, "/api/v1/projects/p1/pipelines/ci", jsonBody(t, map[string]string{"yaml": apiPipelineYAML})); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, "/api/v1/projects/p1/pipelines", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"ci"`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPost, "/api/v1/projects/p1/pipelines/ci/apply", `{"app":"other"}`); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "apps set-project other") {
		t.Fatalf("apply to app outside project: %d %s", rec.Code, rec.Body.String())
	}
	missing := do(http.MethodPost, "/api/v1/projects/p1/pipelines/ci/apply", `{"app":"nope"}`)
	if missing.Code != http.StatusNotFound || strings.Contains(missing.Body.String(), "set-project") {
		t.Fatalf("missing app: %d %s", missing.Code, missing.Body.String())
	}
	if rec := do(http.MethodPost, "/api/v1/projects/p1/pipelines/ci/apply", `{"app":"web"}`); rec.Code != http.StatusOK {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetPipelineByName(ctx, "web", "ci"); err != nil {
		t.Fatalf("applied pipeline missing: %v", err)
	}
	rec := do(http.MethodPost, "/api/v1/pipelines/graph", jsonBody(t, map[string]string{"yaml": apiPipelineYAML}))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"nodes"`) {
		t.Fatalf("graph: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodDelete, "/api/v1/projects/p1/pipelines/ci", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
}
