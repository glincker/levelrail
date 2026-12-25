package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

const privilegedPipelineYAML = "version: 1\nname: ci\non: { manual: {}, api: true }\njobs:\n  t:\n    image: alpine\n    steps:\n      - run: echo hi\n    finally:\n      - uses: run-job\n        with: { command: ./m.sh }\n"

const backupPipelineYAML = "version: 1\nname: ci\njobs:\n  t:\n    steps:\n      - uses: backup\n        with: { database: main, target: tgt }\n"

func TestPipelinePrivilegedStepsRefusedWithoutAbility(t *testing.T) {
	rt, db, runner := newPipelineRouter(t)
	ctx := context.Background()
	seedScheduledTaskApp(t, db, "web")
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "t1", Name: "dep", TokenHash: hashToken("dep-secret"), Abilities: []string{AbilityRead, AbilityWrite, AbilityDeploy}}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	save := func(id, name, yaml string) store.Pipeline {
		p, err := db.SavePipeline(ctx, store.Pipeline{ID: id, AppName: "web", Name: name, YAML: yaml, Enabled: true, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	newRun := func(id, pipelineID, def string) {
		if _, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: id, PipelineID: pipelineID, AppName: "web", TriggerKind: "manual", Definition: def, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	p := save("p1", "ci", privilegedPipelineYAML)
	newRun("r1", p.ID, privilegedPipelineYAML)
	// The old snapshot is harmless but a plain rerun would run the current YAML.
	newRun("r2", p.ID, apiPipelineYAML)
	d, err := db.AddPipelineWebhookDelivery(ctx, store.PipelineWebhookDelivery{ID: "d1", PipelineID: p.ID, ReceivedAt: now, Outcome: store.WebhookOutcomeStarted})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/apps/web/"
	for _, c := range []struct{ name, method, path, body string }{
		{"save run-job", http.MethodPost, "pipelines", jsonBody(t, map[string]string{"name": "x", "yaml": privilegedPipelineYAML})},
		{"save backup", http.MethodPost, "pipelines", jsonBody(t, map[string]string{"name": "y", "yaml": backupPipelineYAML})},
		{"start", http.MethodPost, "pipelines/ci/runs", `{}`},
		{"rerun", http.MethodPost, "pipeline-runs/r1/rerun", ""},
		{"rerun current yaml", http.MethodPost, "pipeline-runs/r2/rerun", ""},
		{"rerun failed", http.MethodPost, "pipeline-runs/r1/rerun?failed=true", ""},
		{"job retry", http.MethodPost, "pipeline-runs/r1/jobs/t/retry", ""},
		{"fix apply", http.MethodPost, "pipeline-runs/r1/fixes/apply", `{"kind":"add_retries","job":"t"}`},
		{"webhook replay", http.MethodPost, "pipelines/ci/webhook/deliveries/" + d.ID + "/replay", ""},
	} {
		req := httptest.NewRequest(c.method, base+c.path, strings.NewReader(c.body))
		req.Header.Set("Authorization", "Bearer dep-secret")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "require the") {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
		}
	}
	if len(runner.started)+len(runner.jobCalls) != 0 {
		t.Fatalf("runner reached: %v %v", runner.started, runner.jobCalls)
	}
}

func TestPipelineSavedAuthority(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	ctx := context.Background()
	seedScheduledTaskApp(t, db, "web")
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "t1", Name: "root", TokenHash: hashToken("root-secret"), Abilities: []string{AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/pipelines", strings.NewReader(jsonBody(t, map[string]string{"name": "ci", "yaml": privilegedPipelineYAML})))
	req.Header.Set("Authorization", "Bearer root-secret")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	p, err := db.GetPipelineByName(ctx, "web", "ci")
	if err != nil {
		t.Fatal(err)
	}
	check := func(p store.Pipeline, want string) {
		t.Helper()
		err := rt.AuthorizeSaved(ctx, p, pipeline.Privileged{JobApps: []string{"web"}})
		if (want == "" && err != nil) || (want != "" && (err == nil || !strings.Contains(err.Error(), want))) {
			t.Fatalf("AuthorizeSaved = %v, want %q", err, want)
		}
	}
	check(p, "")
	legacy := p
	legacy.GrantType, legacy.GrantID = "", ""
	check(legacy, "re-save")
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	seedScheduledTaskApp(t, db, "web")
	check(p, "not what it was")
	gone := p
	gone.GrantID = "missing"
	check(gone, "no longer exists")
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "t2", Name: "weak", TokenHash: hashToken("weak-secret"), Abilities: []string{AbilityDeploy}}); err != nil {
		t.Fatal(err)
	}
	id, err := db.ServiceInstanceID(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	weak := p
	weak.GrantID, weak.GrantPins = "t2", `{"app:web":"`+id+`"}`
	check(weak, "no longer has")
}
