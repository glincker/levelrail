package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPipelineTestHistoryRoutes(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := t.Context()
	now := time.Now().UTC()
	for _, app := range []string{"web", "other"} {
		seedScheduledTaskApp(t, db, app)
		if _, err := db.SavePipeline(ctx, store.Pipeline{ID: "p-" + app, AppName: app, Name: "ci", YAML: apiPipelineYAML, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	lim := store.PipelineTestHistoryLimits{MaxCases: 10}
	for i, status := range []string{store.TestPassed, store.TestFailed} {
		id := fmt.Sprintf("r%d", i+1)
		if _, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: id, PipelineID: "p-web", AppName: "web", Ref: "main", Definition: apiPipelineYAML, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		cases := []store.PipelineTestCase{{Name: "breaks", Status: status}, {Name: "fine", Status: store.TestPassed}}
		if err := db.RecordPipelineTestResults(ctx, "p-web", id, "t", cases, lim, now); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string, want int, into any) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		if rec.Code != want {
			t.Fatalf("%s status = %d, want %d: %s", path, rec.Code, want, rec.Body.String())
		}
		if into != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatal(err)
			}
		}
	}
	base := "/api/v1/apps/web/pipelines/ci/tests"
	var page pipelineTestPage
	get(base+"?limit=1", http.StatusOK, &page)
	if page.Total != 2 || len(page.Tests) != 1 || page.Tests[0].Name != "breaks" || page.LatestRun.ID != "r2" {
		t.Fatalf("page: %+v", page)
	}
	get(base+"?filter=new_failures", http.StatusOK, &page)
	if page.Total != 1 || !page.Tests[0].NewlyFailing || page.Tests[0].LastPassNumber != 1 {
		t.Fatalf("new failures: %+v", page)
	}
	get(base+"?filter=flaky&offset=5", http.StatusOK, &page)
	if page.Total != 0 || page.Tests == nil {
		t.Fatalf("flaky: %+v", page)
	}
	get(base+"?filter=new_failures", http.StatusOK, &page)
	one := fmt.Sprintf("/tests/%d", page.Tests[0].ID)
	var detail pipelineTestDetail
	get("/api/v1/apps/web/pipelines/ci"+one, http.StatusOK, &detail)
	if detail.Total != 2 || detail.Results[0].RunNumber != 2 {
		t.Fatalf("detail: %+v", detail)
	}
	if detail.Truncated {
		t.Fatalf("complete read marked truncated: %+v", detail)
	}
	t.Setenv("APP_PIPELINE_TEST_HISTORY_MAX_SCAN_ROWS", "1000")
	many := make([]store.PipelineTestCase, 1001)
	for i := range many {
		many[i] = store.PipelineTestCase{Name: fmt.Sprintf("m%d", i), Status: store.TestPassed}
	}
	if err := db.RecordPipelineTestResults(ctx, "p-web", "r2", "big", many, store.PipelineTestHistoryLimits{MaxCases: 2000}, now); err != nil {
		t.Fatal(err)
	}
	get(base, http.StatusOK, &page)
	if !page.Truncated || page.Total != 1000 {
		t.Fatalf("bounded read: truncated=%v total=%d", page.Truncated, page.Total)
	}
	// A test id never resolves through another app's pipeline.
	get("/api/v1/apps/other/pipelines/ci"+one, http.StatusNotFound, nil)
	get(base+"?filter=nope", http.StatusBadRequest, nil)
	get(base+"?limit=0", http.StatusBadRequest, nil)

	reader := storeUserWithAbilitiesForTest(t, db, "tests-reader@example.com", []string{AbilityRead})
	cookie = sessionCookieForTest(t, rt, reader.ID)
	attachTestPolicy(t, db, "deny-web-read", "Deny", AbilityRead, "app:web", store.PrincipalTypeUser, reader.ID)
	get(base, http.StatusForbidden, nil)
	get("/api/v1/apps/web/pipelines/ci"+one, http.StatusForbidden, nil)
}
