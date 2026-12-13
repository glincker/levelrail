package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPipelineFixRequest(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	ctx := context.Background()
	now := time.Now().UTC()
	p, _ := db.SavePipeline(ctx, store.Pipeline{ID: "p1", AppName: "web", Name: "ci", YAML: apiPipelineYAML, Enabled: true, CreatedAt: now, UpdatedAt: now})
	for _, id := range []string{"r1", "r2"} {
		if _, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: id, PipelineID: p.ID, AppName: "web", TriggerKind: "manual", Ref: "main", CommitSHA: "abc123", Definition: apiPipelineYAML, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	code := 2
	_ = db.CreatePipelineJobs(ctx, []store.PipelineJob{{ID: "j1", RunID: "r1", Key: "t", DisplayName: "t", NeedsJSON: "[]", MatrixJSON: "{}", OutputsJSON: "{}", Status: store.PipelineStatusFailed, Reason: "step failed",
		Steps: []store.PipelineStep{{Index: 0, Name: "build", Kind: "run", Status: store.PipelineStatusFailed, Reason: "exit 2", ExitCode: &code}}}})
	if err := db.SetPipelineStepStatus(ctx, "j1", 0, store.PipelineStatusFailed, "exit 2", &code, 1, nil, &now); err != nil {
		t.Fatal(err)
	}
	var lines []store.PipelineLogLine
	for i := range fixRequestLogTail + 20 {
		lines = append(lines, store.PipelineLogLine{RunID: "r1", JobKey: "t", Stream: "stdout", Line: fmt.Sprintf("line %d", i), CreatedAt: now})
	}
	_ = db.AppendPipelineLogs(ctx, lines)
	h := rt.Handler()
	do := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, authedRequest(t, cookie, method, path, ""))
		return rec
	}

	if rec := do(http.MethodGet, "/api/v1/apps/web/pipeline-runs/r1/fix-request"); rec.Code != http.StatusNotFound {
		t.Fatalf("before propose: %d", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/v1/apps/web/pipeline-runs/r2/fix-request"); rec.Code != http.StatusConflict {
		t.Fatalf("a run that did not fail: %d", rec.Code)
	}
	_ = db.SetPipelineRunStatus(ctx, "r1", store.PipelineStatusFailed, "job t failed", nil, &now)

	rec := do(http.MethodPost, "/api/v1/apps/web/pipeline-runs/r1/fix-request")
	if rec.Code != http.StatusOK {
		t.Fatalf("propose: %d %s", rec.Code, rec.Body.String())
	}
	var req pipelineFixRequest
	if err := json.Unmarshal(rec.Body.Bytes(), &req); err != nil {
		t.Fatal(err)
	}
	if req.Job != "t" || req.Step != "build" || req.ExitCode == nil || *req.ExitCode != 2 || req.CommitSHA != "abc123" || req.Pipeline != "ci" || req.Definition != apiPipelineYAML {
		t.Fatalf("request = %+v", req)
	}
	if len(req.LogTail) != fixRequestLogTail || !strings.HasSuffix(req.LogTail[len(req.LogTail)-1], fmt.Sprint(fixRequestLogTail+19)) {
		t.Fatalf("log tail has %d lines, last %q", len(req.LogTail), req.LogTail[len(req.LogTail)-1])
	}

	rec = do(http.MethodGet, "/api/v1/apps/web/pipeline-runs/r1/fix-request")
	var stored pipelineFixRequest
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &stored) != nil || stored.RunID != "r1" || len(stored.LogTail) != fixRequestLogTail {
		t.Fatalf("stored: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, "/api/v1/apps/other/pipeline-runs/r1/fix-request"); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-app read: %d", rec.Code)
	}
}

func TestPipelineFixRequestBlankNameResolvedOnRead(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	ctx := context.Background()
	now := time.Now().UTC()
	p, _ := db.SavePipeline(ctx, store.Pipeline{ID: "p1", AppName: "web", Name: "ci", YAML: apiPipelineYAML, Enabled: true, CreatedAt: now, UpdatedAt: now})
	if _, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: "r1", PipelineID: p.ID, AppName: "web", TriggerKind: "manual", Ref: "main", Definition: apiPipelineYAML, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePipelineFixRequest(ctx, "r1", `{"run_id":"r1","pipeline":""}`); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/pipeline-runs/r1/fix-request", ""))
	var got pipelineFixRequest
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Pipeline != "ci" {
		t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}
}
