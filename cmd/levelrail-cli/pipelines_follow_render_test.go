package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestFollowRendererPrintsJobLinesOnce(t *testing.T) {
	var out bytes.Buffer
	r := newFollowRenderer(&out, false)
	events := []apiclient.PipelineStreamEvent{
		{Name: "stage", Stage: &apiclient.PipelineStageEvent{Job: "build", Status: "running", Node: "local"}},
		{Line: &apiclient.PipelineLogLine{ID: 1, Job: "build", Line: "compiling"}},
		{Name: "stage", Stage: &apiclient.PipelineStageEvent{Job: "build", Status: "running", Node: "local"}},
		{Name: "stage", Stage: &apiclient.PipelineStageEvent{Job: "build", Status: "succeeded", DurationMS: 2400, Node: "local"}},
		{Name: "cache", Cache: &apiclient.PipelineCacheEvent{Job: "build", Cache: apiclient.PipelineCacheInfo{State: "hit"}}},
	}
	for _, ev := range events {
		if err := r.handle(ev); err != nil {
			t.Fatal(err)
		}
	}
	want := "== build: running on local\n[build] compiling\n== build: succeeded in 2.4s on local\n== build: cache hit\n"
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestFollowRendererJSONKeepsLinesPlainAndWrapsTyped(t *testing.T) {
	var out bytes.Buffer
	r := newFollowRenderer(&out, true)
	_ = r.handle(apiclient.PipelineStreamEvent{Line: &apiclient.PipelineLogLine{ID: 1, Job: "j", Line: "hi"}})
	_ = r.handle(apiclient.PipelineStreamEvent{Name: "stage", Raw: []byte(`{"job":"j"}`)})
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"line":"hi"`) || lines[1] != `{"data":{"job":"j"},"event":"stage"}` {
		t.Fatalf("got %q", lines)
	}
}

func TestFollowRendererStageJobLine(t *testing.T) {
	var out bytes.Buffer
	r := newFollowRenderer(&out, false)
	events := []apiclient.PipelineStreamEvent{
		{Name: "stage", Stage: &apiclient.PipelineStageEvent{StageName: "test", Job: "unit", Status: "pending"}},
		{Name: "stage", Stage: &apiclient.PipelineStageEvent{StageName: "test", Job: "unit", Status: "pending"}},
		{Name: "stage", Stage: &apiclient.PipelineStageEvent{StageName: "test", Job: "unit", Status: "failed", DurationMS: 1500, Node: "n1", NodeWhy: "warm"}},
		{Name: "stage", Stage: &apiclient.PipelineStageEvent{Job: "lint", Status: "running"}},
	}
	for _, ev := range events {
		if err := r.handle(ev); err != nil {
			t.Fatal(err)
		}
	}
	want := "== test/unit: pending\n== test/unit: failed in 1.5s on n1 (warm)\n== lint: running\n"
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}
