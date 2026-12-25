package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

const (
	rerunTestYAML = "version: 1\nname: test\non: { manual: {} }\njobs:\n  t:\n    image: alpine\n    steps:\n      - run: make test\n"
	rerunShipYAML = "version: 1\nname: ship\non:\n  pipeline: { pipelines: [test] }\njobs:\n  d:\n    steps:\n      - uses: deploy\n        with: { image: nginx }\n      - uses: deploy\n        with: {\"service\": \"" + appB + "\", image: nginx}\n"
	rerunOwnYAML  = "version: 1\nname: own\non: { manual: {} }\njobs:\n  d:\n    steps:\n      - uses: deploy\n        with: { image: nginx }\n"
)

func failedRunForTest(t *testing.T, db *store.DB, name, definition string, at time.Time) store.PipelineRun {
	t.Helper()
	ctx := context.Background()
	p, err := db.SavePipeline(ctx, store.Pipeline{ID: "pl_" + name, AppName: appA, Name: name, YAML: definition, Enabled: true, CreatedAt: at, UpdatedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: "run_" + name, PipelineID: p.ID, AppName: appA, TriggerKind: pipeline.TriggerManual, Definition: definition, CreatedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetPipelineRunStatus(ctx, run.ID, store.PipelineStatusFailed, "failed", &at, &at); err != nil {
		t.Fatal(err)
	}
	return run
}

func rerunEffectsForTest(t *testing.T, rt *Router, cookie *http.Cookie, runID string) *pipelineRerunEffects {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/"+appA+"/pipeline-runs/"+runID, ""))
	var res pipelineRunResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("get run: %d %s (%v)", rec.Code, rec.Body.String(), err)
	}
	if res.Rerun == nil {
		t.Fatalf("no rerun effects: %s", rec.Body.String())
	}
	return res.Rerun
}

func saveDeployForTest(t *testing.T, db *store.DB, id, app, source string, at time.Time) {
	t.Helper()
	if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{ID: id, ServiceName: app, Image: "nginx:9", Source: source,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: at}); err != nil {
		t.Fatal(err)
	}
}

func TestPipelineRunRerunEffects_ChainedDeploy(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-time.Hour)
	run := failedRunForTest(t, f.db, "test", rerunTestYAML, at)
	if _, err := f.db.SavePipeline(ctx, store.Pipeline{ID: "pl_ship", AppName: appA, Name: "ship", YAML: rerunShipYAML, Enabled: true, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	root := sessionCookieForTest(t, f.rt, storeUserWithAbilitiesForTest(t, f.db, "root@rerun.test", []string{AbilityRoot}).ID)
	member := f.cookies[store.TeamRoleDeveloper]

	got := rerunEffectsForTest(t, f.rt, root, run.ID)
	if !got.Known || !slices.Equal(got.Targets, []string{appA, appB}) || got.HiddenTargets != 0 || !slices.Equal(got.Starts, []string{"ship"}) || got.NewerDeployment {
		t.Fatalf("root effects = %+v", got)
	}

	// Another team's app is counted, never named, and its deploys stay private.
	saveDeployForTest(t, f.db, "dep_b", appB, store.DeployAttemptSourceManual, at.Add(time.Minute))
	got = rerunEffectsForTest(t, f.rt, member, run.ID)
	if !got.Known || !slices.Equal(got.Targets, []string{appA}) || got.HiddenTargets != 1 || got.NewerDeployment {
		t.Fatalf("member effects = %+v", got)
	}
	if got = rerunEffectsForTest(t, f.rt, root, run.ID); !got.NewerDeployment {
		t.Fatalf("a later manual deploy was missed: %+v", got)
	}
}

func TestPipelineRunRerunEffects_NewerDeployment(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-time.Hour)
	run := failedRunForTest(t, f.db, "own", rerunOwnYAML, at)
	if err := f.db.CreatePipelineJobs(ctx, []store.PipelineJob{{ID: "job_d", RunID: run.ID, Key: "d", DisplayName: "d", NeedsJSON: "[]", MatrixJSON: "{}", OutputsJSON: "{}",
		Status: store.PipelineStatusFailed, Steps: []store.PipelineStep{{Index: 0, Name: "deploy", Kind: pipeline.KindDeploy}}}}); err != nil {
		t.Fatal(err)
	}
	start, end := at.Add(time.Minute), at.Add(5*time.Minute)
	if err := f.db.SetPipelineStepStatus(ctx, "job_d", 0, store.PipelineStatusFailed, "", nil, 1, &start, &end); err != nil {
		t.Fatal(err)
	}
	member := f.cookies[store.TeamRoleDeveloper]
	newer := func() bool {
		got := rerunEffectsForTest(t, f.rt, member, run.ID)
		if !got.Known || !slices.Equal(got.Targets, []string{appA}) {
			t.Fatalf("effects = %+v", got)
		}
		return got.NewerDeployment
	}
	saveDeployForTest(t, f.db, "dep_before", appA, store.DeployAttemptSourceManual, at.Add(-time.Minute))
	saveDeployForTest(t, f.db, "dep_own", appA, store.DeployAttemptSourceImage, start.Add(time.Second))
	saveDeployForTest(t, f.db, "dep_restart", appA, store.DeployAttemptSourceRestart, end.Add(time.Minute))
	if newer() {
		t.Fatal("the run's own deploy and a restart are not newer deployments")
	}
	// Someone replaced the image while the step was still waiting for its own.
	saveDeployForTest(t, f.db, "dep_other", appA, store.DeployAttemptSourceImage, start.Add(time.Minute))
	if !newer() {
		t.Fatal("a deploy by someone else was missed")
	}
}

func TestPipelineRunRerunEffects_UnknownIsNeverHarmless(t *testing.T) {
	f := newTeamFixture(t)
	at := time.Now().UTC().Add(-time.Hour)
	member := f.cookies[store.TeamRoleDeveloper]
	broken := failedRunForTest(t, f.db, "broken", "jobs: [", at)
	if got := rerunEffectsForTest(t, f.rt, member, broken.ID); got.Known {
		t.Fatalf("unreadable definition: %+v", got)
	}
	own := failedRunForTest(t, f.db, "own", rerunOwnYAML, at)
	if _, err := f.db.ExecContext(context.Background(), "DROP TABLE deploy_attempts"); err != nil {
		t.Fatal(err)
	}
	if got := rerunEffectsForTest(t, f.rt, member, own.ID); got.Known {
		t.Fatalf("unreadable deploy history: %+v", got)
	}
}
