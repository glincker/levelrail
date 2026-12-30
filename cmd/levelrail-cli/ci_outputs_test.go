package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestWriteCIOutputsFailedDeploy(t *testing.T) {
	dir := t.TempDir()
	out, sum := filepath.Join(dir, "out"), filepath.Join(dir, "sum")
	r := deploysWaitResult{App: "web", DeployID: "d1", Status: "failed",
		Failure: &apiclient.DeployFailure{Code: "boom", Cause: "exit 1\noutcome=healthy", LogExcerpt: "SECRET=x"}}
	var stderr bytes.Buffer
	writeCIOutputs(nil, r, &stderr, envOf(map[string]string{"GITHUB_OUTPUT": out, "GITHUB_STEP_SUMMARY": sum}))

	gotOut, err := os.ReadFile(out) //nolint:gosec // test temp file
	if err != nil || string(gotOut) != "deploy_id=d1\noutcome=failed\n" {
		t.Fatalf("outputs = %q, %v", gotOut, err)
	}
	gotSum, err := os.ReadFile(sum) //nolint:gosec // test temp file
	if err != nil || !strings.Contains(string(gotSum), "boom: exit 1 outcome=healthy") || strings.Contains(string(gotSum), "SECRET") {
		t.Fatalf("summary = %q, %v", gotSum, err)
	}
}
