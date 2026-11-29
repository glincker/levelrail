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

func seedStreamRun(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	p, _ := db.SavePipeline(ctx, store.Pipeline{ID: "p1", AppName: "web", Name: "ci", YAML: apiPipelineYAML, Enabled: true, CreatedAt: now, UpdatedAt: now})
	if _, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: "r1", PipelineID: p.ID, AppName: "web", TriggerKind: "manual", Definition: apiPipelineYAML, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreatePipelineJobs(ctx, []store.PipelineJob{{ID: "j1", RunID: "r1", Key: "t", Stage: "test", NeedsJSON: "[]", MatrixJSON: "{}", Status: "pending",
		Steps: []store.PipelineStep{{Index: 0, Name: "go test", Kind: "run"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := db.AppendPipelineLogs(ctx, []store.PipelineLogLine{
		{RunID: "r1", JobKey: "t", StepIndex: 0, Stream: "stdout", Line: "one", CreatedAt: now},
		{RunID: "r1", JobKey: "t", StepIndex: 0, Stream: "stdout", Line: "two", CreatedAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetPipelineRunStatus(ctx, "r1", store.PipelineStatusSucceeded, "", &now, &now); err != nil {
		t.Fatal(err)
	}
}

func TestPipelineStreamTypedEvents(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	seedStreamRun(t, db)

	get := func(target, lastID string) string {
		req := authedRequest(t, cookie, http.MethodGet, target, "")
		if lastID != "" {
			req.Header.Set("Last-Event-ID", lastID)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	body := get("/api/v1/apps/web/pipeline-runs/r1/logs/stream", "")
	for _, want := range []string{"data: {\"id\":1", "event: status\ndata: {\"scope\":\"run\"", "event: status\ndata: {\"scope\":\"job\"", "event: stage\ndata: {\"job\":\"t\"", "\"scope\":\"step\"", "event: end"} {
		if !strings.Contains(body, want) {
			t.Fatalf("stream missing %q:\n%s", want, body)
		}
	}
	if strings.Index(body, "\"line\":\"one\"") > strings.Index(body, "event: end") {
		t.Fatalf("log after end:\n%s", body)
	}
	if strings.Contains(body, "event: status\nid:") {
		t.Fatalf("typed event carries an id:\n%s", body)
	}

	resumed := get("/api/v1/apps/web/pipeline-runs/r1/logs/stream", "2")
	if strings.Contains(resumed, "\"line\"") {
		t.Fatalf("resume replayed lines:\n%s", resumed)
	}
	if !strings.Contains(resumed, "event: end") {
		t.Fatalf("resume did not end:\n%s", resumed)
	}

	filtered := get("/api/v1/apps/web/pipeline-runs/r1/logs/stream?job=other", "")
	if strings.Contains(filtered, "\"scope\":\"job\"") {
		t.Fatalf("job filter leaked another job:\n%s", filtered)
	}
}

func TestPipelineEventStateEmitsOnlyChanges(t *testing.T) {
	var sb strings.Builder
	st := newPipelineEventState("")
	run := store.PipelineRun{ID: "r", Status: "running"}
	jobs := []store.PipelineJob{{Key: "a", Status: "running", NeedsJSON: "[]", MatrixJSON: "{}"}}
	st.write(&sb, run, jobs)
	first := sb.Len()
	st.write(&sb, run, jobs)
	if sb.Len() != first {
		t.Fatalf("unchanged state emitted again: %q", sb.String())
	}
	jobs[0].Status = "succeeded"
	st.write(&sb, run, jobs)
	if !strings.Contains(sb.String()[first:], `"status":"succeeded"`) {
		t.Fatalf("change not emitted: %q", sb.String())
	}
}
