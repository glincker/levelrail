package pipeline

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const envGateYAML = `
version: 1
jobs:
  ship:
    image: alpine
    environment: production
    steps:
      - run: echo plain
      - run: echo ${{ secrets.TOKEN }}
`

func TestEnvironmentGateHoldsProtectedAndScopesSecrets(t *testing.T) {
	t.Parallel()
	h := newHarness(t, okHandler)
	h.envProtected = func(_ context.Context, _, env string) (bool, bool) { return env == "production", true }
	h.e.Close()
	h.e = h.newEngine()

	run := h.start(h.save(envGateYAML), StartOptions{SHA: "abc"})
	h.until(run.ID, func(store.PipelineRun) bool {
		return h.jobs(run.ID)["ship"].Status == store.PipelineStatusWaitingApproval
	})
	if h.rt.liveContainers() != 0 {
		t.Fatal("job container started before approval")
	}
	approvals, _ := h.db.ListPipelineApprovals(context.Background(), run.ID)
	if len(approvals) != 1 || !strings.Contains(approvals[0].Message, "production") {
		t.Fatalf("approvals = %+v", approvals)
	}
	if ok, err := h.db.DecidePipelineApproval(context.Background(), approvals[0].ID, "approved", "gagan", "", time.Now()); err != nil || !ok {
		t.Fatalf("decide: %v %v", ok, err)
	}
	if got := h.done(run.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("run = %s (%s)\n%s", got.Status, got.Reason, h.dump(run.ID))
	}
	if strings.Contains(h.logs(run.ID), "s3cr3t-value") {
		t.Error("secret leaked into logs")
	}
}

func TestEnvironmentGateSkipsUnprotected(t *testing.T) {
	t.Parallel()
	h := newHarness(t, okHandler)
	h.envProtected = func(context.Context, string, string) (bool, bool) { return false, true }
	h.e.Close()
	h.e = h.newEngine()
	run := h.start(h.save(envGateYAML), StartOptions{SHA: "abc"})
	if got := h.done(run.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("run = %s (%s)\n%s", got.Status, got.Reason, h.dump(run.ID))
	}
	if n, _ := h.db.ListPipelineApprovals(context.Background(), run.ID); len(n) != 0 {
		t.Fatalf("unexpected approvals: %+v", n)
	}
}

func TestEnvironmentGateFailsClosedWithoutLookup(t *testing.T) {
	t.Parallel()
	h := newHarness(t, okHandler)
	run := h.start(h.save(envGateYAML), StartOptions{SHA: "abc"})
	h.until(run.ID, func(store.PipelineRun) bool {
		return h.jobs(run.ID)["ship"].Status == store.PipelineStatusWaitingApproval
	})
	approvals, _ := h.db.ListPipelineApprovals(context.Background(), run.ID)
	if len(approvals) != 1 || !strings.Contains(approvals[0].Message, "not found") {
		t.Fatalf("approvals = %+v", approvals)
	}
}

func TestEnvironmentJobRejectsSecretInJobEnv(t *testing.T) {
	t.Parallel()
	_, issues := Validate([]byte("version: 1\njobs:\n  ship:\n    image: alpine\n    environment: production\n    env:\n      T: ${{ secrets.TOKEN }}\n    steps:\n      - run: echo hi\n"))
	if len(issues) != 1 || !strings.Contains(issues[0].Message, "per step") {
		t.Fatalf("issues = %+v", issues)
	}
}
