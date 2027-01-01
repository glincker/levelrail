package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintDeploymentsTableShowsFailureReason(t *testing.T) {
	summary := "build failed:\nexit 1"
	var out strings.Builder
	printDeploymentsTable(&out, apiclient.DeploymentList{Items: []apiclient.DeploymentResource{
		{ID: "dep_cause", Status: "failed", ErrorSummary: &summary, Failure: &apiclient.DeployFailure{Cause: "port 3000 never opened"}},
		{ID: "dep_summary", Status: "failed", ErrorSummary: &summary},
		{ID: "dep_refused", Status: "refused", Reason: "deploy freeze"},
		{ID: "dep_ok", Status: "ready", Reason: "not a failure"},
	}})
	got := out.String()
	for _, want := range []string{"why dep_cause: port 3000 never opened", "why dep_summary: build failed: exit 1", "why dep_refused: deploy freeze"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "why dep_ok") {
		t.Errorf("ready deployment got a reason:\n%s", got)
	}
}
