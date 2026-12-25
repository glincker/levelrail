package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/repofix"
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

func TestRunAppsRepair_RepoFixPreview(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, apiclient.RepoFixPreview{DeployID: "dep_1", Repo: "acme/web", Fixes: []repofix.Fix{{
		Code: repofix.CodeNodeVersion, Path: "package.json", Digest: "d1", Diff: []repofix.DiffLine{{Op: "+", Text: "x\x1b[2J"}},
	}}})
	t.Cleanup(srv.Close)

	stdout, _ := runCLIExpectOK(t, []string{"apps", "repair", "web", "--repo-fix", "--api-url", srv.URL})
	if gotPath != "/api/v1/apps/web/repo-fix" || !strings.Contains(stdout, "--open-pr node_version --digest d1 --deploy dep_1") || strings.Contains(stdout, "\x1b") {
		t.Errorf("path = %q stdout = %q", gotPath, stdout)
	}
}

func TestRunAppsRepair_RepoFixNamesMergeRequestOnGitLab(t *testing.T) {
	srv := newListEchoServer(t, nil, map[string]any{
		"provider": "gitlab", "pull_request": map[string]any{"number": 9, "url": "https://git.test/mr/9"},
	})
	t.Cleanup(srv.Close)

	stdout, _ := runCLIExpectOK(t, []string{"apps", "repair", "web", "--open-pr", "node_version", "--digest", "d1", "--deploy", "dep_1", "--api-url", srv.URL})
	if !strings.Contains(stdout, "merge request #9 opened: https://git.test/mr/9") {
		t.Errorf("stdout = %q", stdout)
	}
}
