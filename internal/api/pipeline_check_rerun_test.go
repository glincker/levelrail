package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

const checkRerunYAML = `version: 1
name: ci
on:
  pull_request:
    forks: allow
jobs:
  test:
    image: alpine
    steps:
      - run: "true"
`

func newCheckRerunFixture(t *testing.T, isolation string) (*prCmdFixture, store.PipelineRun) {
	t.Helper()
	f := newPRCmdFixture(t, testPRCommentConfig(), true)
	ctx := context.Background()
	n := 0
	engine := pipeline.New(pipeline.Config{Store: f.db, NewID: func() string { n++; return fmt.Sprintf("id%d", n) }})
	f.rt.pipelineStore, f.rt.pipelineRunner = f.db, engine
	p := store.Pipeline{ID: "p1", AppName: "web", Name: "ci", YAML: checkRerunYAML, Enabled: true}
	p, err := f.db.SavePipeline(ctx, p)
	if err != nil {
		t.Fatalf("SavePipeline() error = %v", err)
	}
	run, err := engine.Start(ctx, p, pipeline.StartOptions{Trigger: pipeline.TriggerPullRequest, Ref: "refs/heads/feature-x", SHA: "sha1", BaseBranch: "main", PRNumber: 7, Isolation: isolation})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if err := f.db.SetPipelineRunCheck(ctx, run.ID, "test", 55, "x"); err != nil {
		t.Fatalf("SetPipelineRunCheck() error = %v", err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE pipeline_runs SET status = ? WHERE id = ?`, store.PipelineStatusFailed, run.ID); err != nil {
		t.Fatal(err)
	}
	return f, run
}

func (f *prCmdFixture) rerequest(sender, secret, delivery string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{
		"action": "rerequested", "check_run": map[string]any{"id": 55, "head_sha": "sha1"},
		"sender": map[string]any{"login": sender, "type": "User"}, "repository": map[string]any{"full_name": "org/web"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/web", bytes.NewReader(body))
	req.Header.Set("X-GitHub-Event", "check_run")
	req.Header.Set("X-GitHub-Delivery", delivery)
	req.Header.Set("X-Hub-Signature-256", sign([]byte(secret), body))
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	return rec
}

func checkRuns(t *testing.T, f *prCmdFixture) []store.PipelineRun {
	t.Helper()
	runs, err := f.db.ListPipelineRunsForCommit(context.Background(), "web", "sha1", 10)
	if err != nil {
		t.Fatalf("ListPipelineRunsForCommit() error = %v", err)
	}
	return runs
}

func TestCheckRerun_ForgedSignatureAndOutsider(t *testing.T) {
	f, _ := newCheckRerunFixture(t, "")
	if rec := f.rerequest("octo", "wrong", "d1"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("forged signature: %d %s", rec.Code, rec.Body.String())
	}
	f.rerequest("stranger", f.secret, "d2")
	if got := len(checkRuns(t, f)); got != 1 {
		t.Fatalf("runs = %d, want 1", got)
	}
}

func TestCheckRerun_WriterRerunsOnceAcrossRedelivery(t *testing.T) {
	f, old := newCheckRerunFixture(t, store.PipelineIsolationRestricted)
	if rec := f.rerequest("octo", f.secret, "d1"); rec.Code != http.StatusAccepted {
		t.Fatalf("rerequest: %d %s", rec.Code, rec.Body.String())
	}
	f.rerequest("octo", f.secret, "d2")
	runs := checkRuns(t, f)
	if len(runs) != 2 {
		t.Fatalf("runs = %d, want 2", len(runs))
	}
	for _, r := range runs {
		if r.ID != old.ID && (r.Isolation != store.PipelineIsolationRestricted || r.PRNumber != 7 || r.TriggerKind != pipeline.TriggerPullRequest || !strings.Contains(r.RerunNote, "check")) {
			t.Errorf("rerun = %+v", r)
		}
	}
}

func TestCheckRerun_ForkKeepsIsolationAndNeedsOptIn(t *testing.T) {
	f, old := newCheckRerunFixture(t, store.PipelineIsolationFork)
	f.gh.pr = prCmdOpenPR("evil/web", "main")
	f.rerequest("octo", f.secret, "d1")
	if got := len(checkRuns(t, f)); got != 1 {
		t.Fatalf("fork rerun without opt-in: runs = %d", got)
	}
	gs, err := f.db.GetGitSource(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetGitSourcePRCommentCommandsForks(context.Background(), gs.ServiceName, true); err != nil {
		t.Fatal(err)
	}
	// Forget the claim so the same body counts as a later rerequest.
	if _, err := f.db.ExecContext(context.Background(), `DELETE FROM pr_comment_commands`); err != nil {
		t.Fatal(err)
	}
	f.rerequest("octo", f.secret, "d3")
	runs := checkRuns(t, f)
	if len(runs) != 2 {
		t.Fatalf("fork rerun with opt-in: runs = %d", len(runs))
	}
	for _, r := range runs {
		if r.ID != old.ID && r.Isolation != store.PipelineIsolationFork {
			t.Errorf("fork rerun isolation = %q", r.Isolation)
		}
	}
}

func TestRequiredChecks_ListsNamesAndWarnsOnRename(t *testing.T) {
	f, old := newCheckRerunFixture(t, "")
	ctx := context.Background()
	if _, err := f.db.ExecContext(ctx, `UPDATE pipelines SET yaml = ? WHERE id = ?`, strings.Replace(checkRerunYAML, "  test:\n", "  unit:\n", 1), old.PipelineID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `INSERT INTO pipeline_jobs (id, run_id, job_key, display_name, status) VALUES ('j1', ?, 'test', 'test', 'failed')`, old.ID); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, f.rt, f.db)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/pipeline-checks", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/pipeline/ci / unit") || !strings.Contains(rec.Body.String(), "ci / test") {
		t.Fatalf("pipeline-checks: %d %s", rec.Code, rec.Body.String())
	}
}
