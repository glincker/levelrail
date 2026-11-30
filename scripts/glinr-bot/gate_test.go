package main

import (
	"strings"
	"testing"
)

func TestDecideState(t *testing.T) {
	cases := []struct {
		name string
		in   StateInput
		want string
	}{
		{"blocked wins over failure", StateInput{Blocked: true, RequiredFail: true}, StateBlocked},
		{"failed required needs author", StateInput{RequiredFail: true}, StateNeedsAuthor},
		{"pending keeps current", StateInput{RequiredWait: true}, ""},
		{"draft keeps current", StateInput{Draft: true}, ""},
		{"green without approval needs review", StateInput{}, StateNeedsReview},
		{"green with human approval is ready", StateInput{HumanApproved: true}, StateReady},
		{"green with rule approval is ready", StateInput{RuleApproves: true}, StateReady},
	}
	for _, tc := range cases {
		if got := DecideState(tc.in); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestRenderGateGroupsAndSteps(t *testing.T) {
	gp := GatePolicy{Required: []string{"CI required", "secret-scan / gitleaks"}}
	rep := BuildGate(gp, []CheckRun{
		{Name: "CI required", Status: "completed", Conclusion: "failure", URL: "https://x/1"},
		{Name: "zizmor", Status: "completed", Conclusion: "success"},
		{Name: "proof", Status: "completed", Conclusion: "skipped"},
	})
	got := renderGate(rep, StateNeedsAuthor, 0)
	for _, want := range []string{
		"| required | [CI required](https://x/1) | fail |",
		"| required | secret-scan / gitleaks | pending |",
		"| advisory | zizmor | pass |",
		"| skipped | proof | skipped |",
		"State: `state/needs-author`",
		"- Fix the failing required check: CI required.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Index(got, "| required |") > strings.Index(got, "| skipped |") {
		t.Error("required rows must come before skipped rows")
	}
}
