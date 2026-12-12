package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintPipelineRunShowsEstimatedCostOnlyWhenPriced(t *testing.T) {
	var out bytes.Buffer
	printPipelineRun(&out, apiclient.PipelineRunResource{Number: 3, PipelineName: "ci", Status: "succeeded", ComputeSeconds: 90, CostMicros: 3000})
	if !strings.Contains(out.String(), "est. cost: 0.0030 (1.5 compute min)") {
		t.Fatalf("got %q", out.String())
	}
	out.Reset()
	printPipelineRun(&out, apiclient.PipelineRunResource{Number: 3, PipelineName: "ci", Status: "succeeded", ComputeSeconds: 90})
	if strings.Contains(out.String(), "est. cost") {
		t.Fatalf("an unpriced run must not print a cost: %q", out.String())
	}
}
