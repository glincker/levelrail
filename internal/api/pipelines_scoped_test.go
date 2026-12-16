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

const scopedPipelineYAML = "version: 1\nname: nightly\non:\n  api: true\n  manual: {}\njobs:\n  t:\n    image: alpine\n    steps:\n      - run: echo hi\n"

func TestScopedPipelines_CreateRunAndAuthz(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, rt, db)
	writer := newBranchTokenWith(t, db, "writer", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	h := rt.Handler()
	serve := func(req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	admin := func(method, path, body string) *httptest.ResponseRecorder {
		return serve(authedRequest(t, cookie, method, path, body))
	}
	member := func(method, path, body string) *httptest.ResponseRecorder {
		return serve(bearerRequest(method, path, body, writer))
	}
	body := jsonBody(t, map[string]string{"yaml": scopedPipelineYAML})

	for _, path := range []string{"/api/v1/instance/pipelines", "/api/v1/instance/pipeline-runs"} {
		if rec := member(http.MethodGet, path, ""); rec.Code != http.StatusForbidden {
			t.Errorf("non admin GET %s = %d, want 403", path, rec.Code)
		}
	}
	if rec := member(http.MethodPost, "/api/v1/instance/pipelines", body); rec.Code != http.StatusForbidden {
		t.Errorf("non admin create = %d, want 403", rec.Code)
	}
	for _, base := range []string{"/api/v1/instance/pipelines", "/api/v1/projects/p1/scoped-pipelines"} {
		if rec := admin(http.MethodPost, base, body); rec.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", base, rec.Code, rec.Body.String())
		}
		rec := admin(http.MethodPost, base+"/nightly/runs", "")
		if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"app":""`) {
			t.Fatalf("run %s: %d %s", base, rec.Code, rec.Body.String())
		}
	}
	if rec := member(http.MethodGet, "/api/v1/projects/p1/scoped-pipelines", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"scope":"project"`) {
		t.Errorf("project list: %d %s", rec.Code, rec.Body.String())
	}
	if rec := member(http.MethodGet, "/api/v1/projects/nope/scoped-pipelines", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown project = %d, want 404", rec.Code)
	}

	// The owner key must not work as an app name, and cross app lists hide these runs.
	for _, path := range []string{"/api/v1/apps/@instance/pipelines/nightly", "/api/v1/apps/@project:p1/pipeline-runs"} {
		if rec := member(http.MethodGet, path, ""); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, rec.Code)
		}
	}
	if rec := admin(http.MethodGet, "/api/v1/pipeline-runs", ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "nightly") {
		t.Errorf("cross app runs: %d %s", rec.Code, rec.Body.String())
	}

	bad := jsonBody(t, map[string]string{"name": "bad", "yaml": "version: 1\njobs:\n  t:\n    image: alpine\n    steps:\n      - run: echo ${{ secrets.TOKEN }}\n"})
	if rec := admin(http.MethodPost, "/api/v1/instance/pipelines", bad); rec.Code != http.StatusBadRequest {
		t.Errorf("secrets in a scoped pipeline = %d, want 400", rec.Code)
	}

	if err := db.DeleteProject(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if left, err := db.ListPipelines(ctx, store.ProjectPipelineOwner("p1")); err != nil || len(left) != 0 {
		t.Errorf("pipelines after project delete = %v, %v", left, err)
	}
}
