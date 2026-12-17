package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type namespacedSecrets map[string]string

func (f namespacedSecrets) Resolve(_ context.Context, ns, key string) (string, error) {
	if v, ok := f[ns+"/"+key]; ok {
		return v, nil
	}
	return "", fmt.Errorf("no secret %s", key)
}

func projectHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, func(s string) execResult {
		if strings.Contains(s, "p1-s3cr3t") {
			return execResult{Output: "token is p1-s3cr3t\n"}
		}
		return execResult{Output: "no secret\n", Exit: 1}
	})
	ctx := context.Background()
	for _, id := range []string{"p1", "p2"} {
		if err := h.db.SaveProject(ctx, store.Project{ID: id, Name: id, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.db.SetProjectEnvVars(ctx, "p1", map[string]string{"REGION": "eu-west"}); err != nil {
		t.Fatal(err)
	}
	for id, key := range map[string]string{"p1": "TOKEN", "p2": "OTHER"} {
		if err := h.db.SetProjectSecretEnvVar(ctx, id, key); err != nil {
			t.Fatal(err)
		}
	}
	h.e.cfg.ProjectEnv = h.db
	h.e.cfg.Ops = &fakeOps{}
	h.e.cfg.Secrets = namespacedSecrets{
		store.ProjectEnvSecretsKey("p1") + "/TOKEN": "p1-s3cr3t",
		store.ProjectEnvSecretsKey("p2") + "/OTHER": "p2-s3cr3t",
	}
	return h
}

func (h *harness) startOwned(owner, yaml string) store.PipelineRun {
	h.t.Helper()
	now := time.Now().UTC()
	p, err := h.db.SavePipeline(context.Background(), store.Pipeline{ID: "pipe-owned", AppName: owner, Name: "n", YAML: yaml, Enabled: true, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		h.t.Fatal(err)
	}
	return h.start(p, StartOptions{})
}

func TestProjectPipelineSecretsAndVarsResolveMasked(t *testing.T) {
	t.Parallel()
	h := projectHarness(t)
	run := h.startOwned(store.ProjectPipelineOwner("p1"), "version: 1\njobs:\n  t:\n    image: a\n    steps:\n      - run: echo ${{ secrets.TOKEN }} ${{ vars.REGION }}\n")
	if got := h.done(run.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("run = %s\n%s", got.Status, h.dump(run.ID))
	}
	if logs := h.logs(run.ID); strings.Contains(logs, "p1-s3cr3t") || !strings.Contains(logs, "token is ***") {
		t.Errorf("secret not masked: %q", logs)
	}
	if script := h.rt.scripts[len(h.rt.scripts)-1]; !strings.Contains(script, "eu-west") || !strings.Contains(script, "${PIPELINE_EXPR_VARS_REGION}") {
		t.Errorf("var not passed to the step: %q", script)
	}
}

func TestProjectPipelineSecretFromAnotherProjectFails(t *testing.T) {
	t.Parallel()
	h := projectHarness(t)
	run := h.startOwned(store.ProjectPipelineOwner("p1"), "version: 1\njobs:\n  t:\n    image: a\n    steps:\n      - run: echo ${{ secrets.OTHER }}\n")
	if got := h.done(run.ID); got.Status != store.PipelineStatusFailed {
		t.Fatalf("run = %s\n%s", got.Status, h.dump(run.ID))
	}
	out := h.dump(run.ID) + h.logs(run.ID)
	if !strings.Contains(out, "not set in this project") || strings.Contains(out, "TOKEN") || strings.Contains(out, "s3cr3t") {
		t.Errorf("unexpected failure output: %q", out)
	}
}

func TestProjectPipelineScheduledRunRefusesSecretsWhenGrantIsGone(t *testing.T) {
	t.Parallel()
	h := projectHarness(t)
	h.e.cfg.Ops = &fakeOps{secretsDenied: errors.New("whoever saved this pipeline no longer has write:sensitive")}
	yaml := "version: 1\non:\n  schedule:\n    - \"0 3 * * *\"\njobs:\n  t:\n    image: a\n    steps:\n      - run: echo ${{ secrets.TOKEN }}\n"
	now := time.Now().UTC()
	p, err := h.db.SavePipeline(context.Background(), store.Pipeline{ID: "pipe-s", AppName: store.ProjectPipelineOwner("p1"), Name: "s", YAML: yaml, Enabled: true, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	run := h.start(p, StartOptions{Trigger: TriggerSchedule})
	if got := h.done(run.ID); got.Status != store.PipelineStatusFailed {
		t.Fatalf("run = %s\n%s", got.Status, h.dump(run.ID))
	}
	if out := h.dump(run.ID) + h.logs(run.ID); !strings.Contains(out, "no longer has write:sensitive") || strings.Contains(out, "s3cr3t") {
		t.Errorf("unexpected failure output: %q", out)
	}
}

func TestScopedIssuesSecretsOnlyInProjectScope(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"run: echo ${{ secrets.A }}", "run: echo ${{ vars.A }}", "run: x\n        secrets: [A]"} {
		def, issues := Validate([]byte("version: 1\njobs:\n  t:\n    image: a\n    steps:\n      - " + step + "\n"))
		if len(issues) > 0 {
			t.Fatal(issues)
		}
		if got := ScopedIssues(def, store.PipelineScopeProject); len(got) != 0 {
			t.Errorf("project %q: %v", step, got)
		}
		if got := ScopedIssues(def, store.PipelineScopeInstance); len(got) != 1 {
			t.Errorf("instance %q: %v", step, got)
		}
	}
}
