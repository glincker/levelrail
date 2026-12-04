package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/fixit"
)

func TestRunAppsRepair_OpenListsProposals(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, fixit.RepairSession{
		ID: "rep_1", Rev: 4, App: "web", Status: fixit.RepairOpen, MaxAttempts: 3,
		Proposals: []fixit.RepairProposal{{N: 1, Label: "Redeploy", Appliable: true}},
	})
	t.Cleanup(srv.Close)

	stdout, _ := runCLIExpectOK(t, []string{"apps", "repair", "web", "--api-url", srv.URL})
	if gotPath != "/api/v1/apps/web/repairs" || !strings.Contains(stdout, "--session rep_1 --approve 1 --rev 4") {
		t.Errorf("path = %q stdout = %q", gotPath, stdout)
	}
}

func TestRunAppsRepair_ApproveNeedsSession(t *testing.T) {
	var out, errOut strings.Builder
	if code := run("levelrail-cli-test", []string{"apps", "repair", "web", "--approve", "1"}, &out, &errOut, envMap()); code != exitValidation {
		t.Errorf("exit = %d, want %d: %s", code, exitValidation, errOut.String())
	}
}
