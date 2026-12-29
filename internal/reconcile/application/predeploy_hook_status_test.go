package application

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPreDeployHookFailure_FailsAttemptAndKeepsReasonThroughBackoff(t *testing.T) {
	v1 := replicaContainerName("web", "img:v1", "", 0)
	rt := pinnedRuntime(t, v1)
	rt.execExitCode = 3
	rt.execStderr = "boom from hook"
	rec := &fakeRollouts{}
	desired := pinnedDesired("blue-green")
	desired.Hooks = &store.ServiceHooks{PreDeploy: "exit 3"}
	shared := NewHandoffBackoff()
	build := func() *Controller {
		return New("web", &fakeStore{svc: desired}, rt, WithPinnedPortRetry(time.Hour), WithHandoffBackoff(shared), WithRolloutRecorder(rec))
	}

	for pass := 1; pass <= 2; pass++ {
		res, err := build().Reconcile(context.Background())
		if err == nil {
			t.Fatalf("pass %d error = nil, want the hook failure", pass)
		}
		cond := conditionOf(t, res)
		if cond.Reason != reasonPreDeployFailed || !strings.Contains(cond.Message, "boom from hook") {
			t.Fatalf("pass %d condition = %+v, want %s with the hook output", pass, cond, reasonPreDeployFailed)
		}
	}
	if len(rt.execCalls) != 1 {
		t.Errorf("execCalls = %d, want 1: no rerun inside the backoff", len(rt.execCalls))
	}
	if len(rec.failed) != 1 || !strings.Contains(rec.failed[0], "boom from hook") {
		t.Errorf("recorded failures = %v, want one with the hook output", rec.failed)
	}
}
