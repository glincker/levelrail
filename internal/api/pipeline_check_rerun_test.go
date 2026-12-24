package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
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

func TestCheckRerun_ForkAndHeldRefused(t *testing.T) {
	f, old := newCheckRerunFixture(t, store.PipelineIsolationFork)
	f.gh.pr = prCmdOpenPR("evil/web", "main")
	if err := f.db.SetGitSourcePRCommentCommandsForks(context.Background(), "web", true); err != nil {
		t.Fatal(err)
	}
	f.rerequest("octo", f.secret, "d1")
	if got := len(checkRuns(t, f)); got != 1 {
		t.Fatalf("fork rerun: runs = %d", got)
	}
	if _, err := f.db.ExecContext(context.Background(), `UPDATE pipeline_runs SET isolation = '', hold_state = ? WHERE id = ?`, store.HoldPending, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(context.Background(), `DELETE FROM pr_comment_commands`); err != nil {
		t.Fatal(err)
	}
	f.gh.pr = prCmdOpenPR("org/web", "main")
	f.rerequest("octo", f.secret, "d2")
	if got := len(checkRuns(t, f)); got != 1 {
		t.Fatalf("held rerun: runs = %d", got)
	}
}

func TestCheckRerun_NonPullRequestRunsRefused(t *testing.T) {
	for _, trigger := range []string{pipeline.TriggerPush, pipeline.TriggerManual, pipeline.TriggerWebhook, pipeline.TriggerSchedule} {
		f, old := newCheckRerunFixture(t, "")
		if _, err := f.db.ExecContext(context.Background(), `UPDATE pipeline_runs SET trigger_kind = ? WHERE id = ?`, trigger, old.ID); err != nil {
			t.Fatal(err)
		}
		f.rerequest("octo", f.secret, "d1")
		f.rerequestSuite("octo", "s1")
		if got := len(checkRuns(t, f)); got != 1 {
			t.Errorf("%s: runs = %d, want 1", trigger, got)
		}
		p, err := f.db.GetPipeline(context.Background(), old.PipelineID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.rt.pipelineRunner.(checkRerunner).RerunFromCheck(context.Background(), old.ID, "me", "main", p); err == nil {
			t.Errorf("%s: engine accepted the rerun", trigger)
		}
	}
}

func TestCheckRerun_SuiteIgnoresRunsWithoutChecks(t *testing.T) {
	f, old := newCheckRerunFixture(t, "")
	if _, err := f.db.ExecContext(context.Background(), `DELETE FROM pipeline_run_checks WHERE run_id = ?`, old.ID); err != nil {
		t.Fatal(err)
	}
	f.rerequestSuite("octo", "s1")
	if got := len(checkRuns(t, f)); got != 1 {
		t.Fatalf("suite rerun without checks: runs = %d", got)
	}
	if err := f.db.SetPipelineRunCheck(context.Background(), old.ID, "test", 55, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(context.Background(), `DELETE FROM pr_comment_commands`); err != nil {
		t.Fatal(err)
	}
	f.rerequestSuite("octo", "s2")
	if got := len(checkRuns(t, f)); got != 2 {
		t.Fatalf("suite rerun with checks: runs = %d", got)
	}
}

func (f *prCmdFixture) rerequestSuite(sender, delivery string) {
	body, _ := json.Marshal(map[string]any{
		"action": "rerequested", "check_suite": map[string]any{"id": 9, "head_sha": "sha1"},
		"sender": map[string]any{"login": sender, "type": "User"}, "repository": map[string]any{"full_name": "org/web"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/web", bytes.NewReader(body))
	req.Header.Set("X-GitHub-Event", "check_suite")
	req.Header.Set("X-GitHub-Delivery", delivery)
	req.Header.Set("X-Hub-Signature-256", sign([]byte(f.secret), body))
	f.rt.Handler().ServeHTTP(httptest.NewRecorder(), req)
}

func TestCheckRerun_ConcurrentRerequestsStartOnce(t *testing.T) {
	f, _ := newCheckRerunFixture(t, "")
	ctx := context.Background()
	gs, err := f.db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	inst, token, owner, repo, ok := f.rt.githubTargetFor(ctx, "web", *gs)
	if !ok {
		t.Fatal("no github target")
	}
	ev := webhook.CheckRerunEvent{Action: "rerequested", CheckRunID: 55, HeadSHA: "sha1", Sender: "octo"}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.rt.rerunFromCheck(ctx, "web", ev, webhook.IssueCommentEvent{Commenter: "octo"}, inst, token, owner, repo)
		}()
	}
	wg.Wait()
	if got := len(checkRuns(t, f)); got != 2 {
		t.Fatalf("runs = %d, want 2", got)
	}
}

func TestCheckRerun_FailedPermissionLookupReleasesClaim(t *testing.T) {
	f, _ := newCheckRerunFixture(t, "")
	f.gh.permStatus = http.StatusInternalServerError
	f.rerequest("octo", f.secret, "d1")
	if got := len(checkRuns(t, f)); got != 1 {
		t.Fatalf("runs after failed lookup = %d, want 1", got)
	}
	f.gh.permStatus = 0
	f.rerequest("octo", f.secret, "d2")
	if got := len(checkRuns(t, f)); got != 2 {
		t.Fatalf("runs after redelivery = %d, want 2", got)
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

func TestPRComment_CIRerunAndCancel(t *testing.T) {
	tests := []struct {
		name, cmd, login, headRepo string
		forksOn, running           bool
		wantRuns                   int
		wantCancel                 bool
	}{
		{name: "writer reruns", cmd: "ci rerun", login: "octo", headRepo: "org/web", wantRuns: 2},
		{name: "outsider cannot rerun", cmd: "ci rerun", login: "stranger", headRepo: "org/web", wantRuns: 1},
		{name: "fork refused", cmd: "ci rerun", login: "octo", headRepo: "evil/web", wantRuns: 1},
		{name: "fork never reruns even with forks on", cmd: "ci rerun", login: "octo", headRepo: "evil/web", forksOn: true, wantRuns: 1},
		{name: "writer cancels", cmd: "ci cancel", login: "octo", headRepo: "org/web", running: true, wantRuns: 1, wantCancel: true},
		{name: "outsider cannot cancel", cmd: "ci cancel", login: "stranger", headRepo: "org/web", running: true, wantRuns: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			f, old := newCheckRerunFixture(t, "")
			f.gh.pr = prCmdOpenPR(tt.headRepo, "main")
			if err := f.db.SetGitSourcePRCommentCommandsForks(ctx, "web", tt.forksOn); err != nil {
				t.Fatal(err)
			}
			if tt.running {
				if _, err := f.db.ExecContext(ctx, `UPDATE pipeline_runs SET status = ? WHERE id = ?`, store.PipelineStatusRunning, old.ID); err != nil {
					t.Fatal(err)
				}
			}
			f.send(commentOpts{body: "/levelrail " + tt.cmd, login: tt.login})
			if got := len(checkRuns(t, f)); got != tt.wantRuns {
				t.Errorf("runs = %d, want %d, reply = %q", got, tt.wantRuns, f.gh.lastReply())
			}
			run, err := f.db.GetPipelineRun(ctx, old.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := run.CancelRequested || run.Status == store.PipelineStatusCancelled; got != tt.wantCancel {
				t.Errorf("cancelled = %v, want %v, reply = %q", got, tt.wantCancel, f.gh.lastReply())
			}
		})
	}
}
