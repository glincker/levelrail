package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRunStatusLinesPrintsOnlyChanges(t *testing.T) {
	seen := map[string]string{}
	run := apiclient.PipelineRunResource{Number: 3, Status: "running", Jobs: []apiclient.PipelineJobView{
		{Key: "test", Status: "running", Steps: []apiclient.PipelineStepView{{Index: 0, Name: "npm ci", Status: "running"}}},
	}}
	if got := runStatusLines(seen, run); len(got) != 3 {
		t.Fatalf("first poll = %v", got)
	}
	if got := runStatusLines(seen, run); len(got) != 0 {
		t.Fatalf("unchanged poll = %v", got)
	}
	run.Jobs[0].Steps[0].Status = "succeeded"
	got := runStatusLines(seen, run)
	if len(got) != 1 || got[0] != "    step npm ci: succeeded" {
		t.Fatalf("changed poll = %v", got)
	}
}

func TestPipelinesLintIsValidate(t *testing.T) {
	var out, errb strings.Builder
	if code := runPipelines("levelrail-cli", []string{"lint"}, &out, &errb, func(string) (string, bool) { return "", false }); code != exitUsage {
		t.Fatalf("lint without a file = %d, want usage", code)
	}
}
