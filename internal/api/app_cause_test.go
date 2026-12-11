package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
)

func TestSummarizeAppConditionsCausePrefersReady(t *testing.T) {
	got := withCause(summarizeAppConditions([]reconcile.Condition{
		{Type: "EgressPolicyReady", Status: reconcile.ConditionFalse, Reason: "PolicyApplyFailed"},
		{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: "ImageNotFound"},
	}))
	if got.Reason != "ImageNotFound" || got.Cause == "" || got.Fix == "" || got.FixTarget != "overview" {
		t.Fatalf("got %+v", got)
	}
}
