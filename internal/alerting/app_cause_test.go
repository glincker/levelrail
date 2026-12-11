package alerting

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/reconcile"
)

func TestEvaluateAppUnhealthyNamesCause(t *testing.T) {
	tracker := NewAppHealthTracker()
	tracker.Record("web-1", "web", true, 3, time.Now())
	tracker.Record("api-1", "api", true, 3, time.Now())
	src := WithCauses(tracker, func(_ context.Context, service string) ([]reconcile.Condition, error) {
		if service != "web" {
			return nil, nil
		}
		return []reconcile.Condition{
			{Type: "EgressPolicyReady", Status: reconcile.ConditionFalse, Reason: "PolicyApplyFailed"},
			{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: "CrashLoopBackOff", Message: "secret log line"},
		}, nil
	}, diagnose.AlertCause)
	_, msg, err := EvaluateAppUnhealthy(context.Background(), src, Rule{Kind: KindAppUnhealthy}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cause: the container keeps crashing\nFix: Find the crash cause", "cause: the health check is failing"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q misses %q", msg, want)
		}
	}
	if strings.Contains(msg, "secret log line") {
		t.Errorf("message leaks condition text: %q", msg)
	}
}
