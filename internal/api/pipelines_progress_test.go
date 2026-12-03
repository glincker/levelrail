package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

func TestPipelineProgressReporting(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	var comments []string
	denyChecks := false
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path)
		if strings.Contains(r.URL.Path, "/check-runs") && denyChecks {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if strings.Contains(r.URL.Path, "/comments") {
			var in struct{ Body string }
			_ = json.Unmarshal(raw, &in)
			comments = append(comments, in.Body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":7}`))
	}))
	defer gh.Close()

	ctx := context.Background()
	rt, db := newPipelineProgressFixture(t, gh.URL)
	secretmask.Add("hunter2-very-secret")
	st := pipelineReportStore(db)
	f := &forge{kind: forgeGitHub, instanceURL: gh.URL, token: "t", repo: "org/web", github: &githubapp.Client{HTTP: gh.Client()}}

	run := seedProgressRun(t, db, "r1", "")
	fork := seedProgressRun(t, db, "r2", store.PipelineIsolationFork)

	req := pipeline.ReportRequest{RunID: run.ID, SHA: run.CommitSHA, State: pipeline.ReportPending, Description: "running", Context: "x/pipeline/ci"}
	if !rt.reportRunCheck(ctx, f, req, "") {
		t.Fatal("check run should replace the status")
	}
	rt.syncPipelineComment(ctx, st, f, run)
	body := comments[len(comments)-1]
	if !strings.Contains(body, "boom") || strings.Contains(body, "hunter2-very-secret") || strings.Contains(body, "```\n@") {
		t.Fatalf("excerpt missing or unredacted: %s", body)
	}
	rt.syncPipelineComment(ctx, st, f, fork)
	if b := comments[len(comments)-1]; strings.Contains(b, "boom") {
		t.Fatalf("fork comment quotes logs: %s", b)
	}
	if err := db.SetPipelineRunStatus(ctx, run.ID, store.PipelineStatusFailed, "", nil, nil); err != nil {
		t.Fatal(err)
	}
	rt.syncPipelineComment(ctx, st, f, run)
	if last := calls[len(calls)-1]; !strings.HasPrefix(last, "PATCH ") {
		t.Fatalf("comment not edited in place: %s", last)
	}

	denyChecks = true
	req.RunID = fork.ID
	if rt.reportRunCheck(ctx, f, req, "") {
		t.Fatal("denied checks must fall back to commit status")
	}

	now := time.Now().UTC()
	if err := db.CreatePipelineStatusLink(ctx, tokenFingerprint("tok"), run.ID, "u", now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	get := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, pipelineStatusPrefix+"tok", nil)
		r.SetPathValue("token", "tok")
		w := httptest.NewRecorder()
		rt.handlePublicPipelineStatus(w, r)
		return w
	}
	if w := get(); w.Code != http.StatusNotFound {
		t.Fatalf("setting off: %d", w.Code)
	}
	t.Setenv("APP_PIPELINE_STATUS_LINKS", "true")
	if w := get(); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "boom") {
		t.Fatalf("status link: %d %s", w.Code, w.Body)
	}
	if _, err := db.RevokePipelineStatusLinks(ctx, run.ID, now); err != nil {
		t.Fatal(err)
	}
	if w := get(); w.Code != http.StatusNotFound {
		t.Fatalf("revoked: %d", w.Code)
	}
	if got := loggablePath(pipelineStatusPrefix + "s3cret"); strings.Contains(got, "s3cret") {
		t.Fatalf("token logged: %s", got)
	}
}

func newPipelineProgressFixture(t *testing.T, instanceURL string) (*Router, *store.DB) {
	t.Helper()
	rt, db, _ := newPipelineRouter(t)
	rt.githubAppClient = &githubapp.Client{HTTP: &http.Client{}}
	if _, err := db.SavePipeline(context.Background(), store.Pipeline{ID: "p1", AppName: "web", Name: "ci", YAML: "jobs: {}", Enabled: true}); err != nil {
		t.Fatalf("save pipeline: %v (%s)", err, instanceURL)
	}
	return rt, db
}

func seedProgressRun(t *testing.T, db *store.DB, id, isolation string) store.PipelineRun {
	t.Helper()
	ctx := context.Background()
	pr := 3
	if isolation != "" {
		pr = 4
	}
	run, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: id, PipelineID: "p1", AppName: "web", TriggerKind: pipeline.TriggerPullRequest, CommitSHA: "abcdef0123", Definition: "jobs: {}", CreatedAt: time.Now().UTC(), Isolation: isolation, PRNumber: pr})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CreatePipelineJobs(ctx, []store.PipelineJob{{ID: id + "-j", RunID: id, Key: "test", Stage: "test", Status: store.PipelineStatusFailed}}); err != nil {
		t.Fatal(err)
	}
	if err := db.AppendPipelineLogs(ctx, []store.PipelineLogLine{{RunID: id, JobKey: "test", Stream: "stdout", Line: "boom hunter2-very-secret ```", CreatedAt: time.Now().UTC()}}); err != nil {
		t.Fatal(err)
	}
	return run
}
