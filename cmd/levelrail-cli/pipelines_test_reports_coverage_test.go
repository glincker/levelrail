package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintTestReportShowsCoverage(t *testing.T) {
	var out bytes.Buffer
	printTestReport(&out, &apiclient.PipelineTestReport{Files: 1, Coverage: &apiclient.PipelineCoverage{
		Format: "lcov", LinesCovered: 13, LinesTotal: 20, BranchesCovered: 2, BranchesTotal: 4, Percent: 65}})
	got := out.String()
	if !strings.Contains(got, "coverage: 65.0% of 20 lines (lcov), branches 50.0%") {
		t.Fatalf("got %q", got)
	}
	if strings.Contains(got, "tests:") {
		t.Fatalf("a coverage only report must not print an empty test line: %q", got)
	}
}
