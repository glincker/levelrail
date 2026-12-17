package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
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

type missingArtifactFiles struct{}

func (missingArtifactFiles) Open(store.PipelineArtifact) (*os.File, error) {
	return nil, os.ErrNotExist
}

func TestScopedPipelines_RunControls(t *testing.T) {
	shortenStreamRecheck(t)
	rt, db, runner := newPipelineRouter(t)
	rt.SetPipelineArtifactFiles(missingArtifactFiles{})
	ctx := context.Background()
	now := time.Now().UTC()
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: now.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	for id, owner := range map[string]string{"rp": store.ProjectPipelineOwner("p1"), "ri": store.InstancePipelineOwner()} {
		p, err := db.CreatePipeline(ctx, store.Pipeline{ID: "pl-" + id, AppName: owner, Name: "nightly", YAML: scopedPipelineYAML, Enabled: true, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: id, PipelineID: p.ID, AppName: owner, TriggerKind: "manual", Definition: scopedPipelineYAML, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := db.SavePipelineArtifact(ctx, store.PipelineArtifact{ID: "art-" + id, RunID: id, JobKey: "t", Name: "out", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	reader := newBranchTokenWith(t, db, "reader", []string{AbilityRead})
	deployer := newBranchTokenWith(t, db, "deployer", []string{AbilityRead, AbilityDeploy})
	h := rt.Handler()
	call := func(token, method, path, body string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, bearerRequest(method, path, body, token))
		return rec.Code
	}
	const proj, inst = "/api/v1/projects/p1/scoped-pipeline-runs/rp", "/api/v1/instance/pipeline-runs/ri"

	cases := []struct {
		token, method, path string
		want                int
	}{
		{reader, http.MethodPost, proj + "/jobs/t/retry", http.StatusForbidden},
		{reader, http.MethodPost, proj + "/jobs/t/cancel", http.StatusForbidden},
		{reader, http.MethodPost, proj + "/hold", http.StatusForbidden},
		{deployer, http.MethodPost, proj + "/jobs/t/retry", http.StatusAccepted},
		{deployer, http.MethodPost, proj + "/jobs/t/cancel", http.StatusAccepted},
		{reader, http.MethodGet, proj + "/artifacts", http.StatusOK},
		{reader, http.MethodGet, proj + "/artifacts/art-rp/download", http.StatusGone},
		{reader, http.MethodGet, proj + "/artifacts/art-ri/download", http.StatusNotFound},
		{reader, http.MethodGet, "/api/v1/projects/p1/scoped-pipeline-runs/ri/artifacts", http.StatusNotFound},
		{deployer, http.MethodGet, inst + "/logs/stream", http.StatusForbidden},
		{deployer, http.MethodGet, inst + "/artifacts", http.StatusForbidden},
		{deployer, http.MethodGet, inst + "/artifacts/art-ri/download", http.StatusForbidden},
		{deployer, http.MethodPost, inst + "/jobs/t/retry", http.StatusForbidden},
		{deployer, http.MethodPost, inst + "/jobs/t/cancel", http.StatusForbidden},
		{deployer, http.MethodPost, inst + "/hold", http.StatusForbidden},
	}
	for _, c := range cases {
		if got := call(c.token, c.method, c.path, ""); got != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, got, c.want)
		}
	}
	if want := []string{"retry:rp:t", "cancel:rp:t"}; !slices.Equal(runner.jobCalls, want) {
		t.Errorf("job calls = %v, want %v", runner.jobCalls, want)
	}

	root := newBranchTokenWith(t, db, "rooter", []string{AbilityRoot, AbilityRead})
	for id, s := range map[string]struct{ token, path string }{"reader": {reader, proj}, "rooter": {root, inst}} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			call(s.token, http.MethodGet, s.path+"/logs/stream", "")
		}()
		select {
		case <-done:
			t.Fatalf("stream %s ended while access was still valid", s.path)
		case <-time.After(200 * time.Millisecond):
		}
		if err := db.RevokeAPIToken(ctx, id); err != nil {
			t.Fatal(err)
		}
		waitClosed(t, done, "scoped log stream "+s.path)
	}
}
