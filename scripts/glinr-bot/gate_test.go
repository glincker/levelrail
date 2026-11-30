package main

import (
	"context"
	"net/http"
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
		{Name: "CI required", Status: "completed", Conclusion: "failure", URL: "https://github.com/o/r/runs/1", AppID: githubActionsAppID},
		{Name: "zizmor", Status: "completed", Conclusion: "success"},
		{Name: "proof", Status: "completed", Conclusion: "skipped"},
	})
	got := renderGate(rep, StateNeedsAuthor, 0)
	for _, want := range []string{
		"| required | [CI required](https://github.com/o/r/runs/1) | fail |",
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

func TestRequiredCheckFromOtherAppDoesNotCount(t *testing.T) {
	gp := GatePolicy{Required: []string{"CI required"}}
	rep := BuildGate(gp, []CheckRun{
		{Name: "CI required", Status: "completed", Conclusion: "success", AppID: 999},
	})
	if len(rep.RequiredPending) != 1 || rep.RequiredPending[0] != "CI required" {
		t.Fatalf("spoofed check must leave the required one pending, got %+v", rep)
	}
}

func TestNewestRunByCompletedAtWins(t *testing.T) {
	gp := GatePolicy{Required: []string{"CI required"}}
	rep := BuildGate(gp, []CheckRun{
		{Name: "CI required", Status: "completed", Conclusion: "success", AppID: githubActionsAppID, CompletedAt: "2026-11-01T10:00:00Z"},
		{Name: "CI required", Status: "completed", Conclusion: "failure", AppID: githubActionsAppID, CompletedAt: "2026-11-01T09:00:00Z"},
	})
	if len(rep.RequiredFailed) != 0 {
		t.Fatalf("older failure must not win over newer success: %+v", rep)
	}
	rep = BuildGate(gp, []CheckRun{
		{Name: "CI required", Status: "completed", Conclusion: "success", AppID: githubActionsAppID, CompletedAt: "2026-11-01T09:00:00Z"},
		{Name: "CI required", Status: "in_progress", AppID: githubActionsAppID},
	})
	if len(rep.RequiredPending) != 1 {
		t.Fatalf("a running rerun is the newest run: %+v", rep)
	}
}

func TestRenderGateEscapesAndRestrictsLinks(t *testing.T) {
	rep := GateReport{Rows: []GateRow{
		{Group: groupAdvisory, Name: "x|y [z](http://evil) @team", Result: "pass", URL: "https://evil.example/a"},
		{Group: groupAdvisory, Name: "ok", Result: "pass", URL: "https://github.com/o/r/runs/2)|x"},
	}}
	got := renderGate(rep, "", 0)
	for _, bad := range []string{"](http://evil)", "https://evil.example", " @team", "x|y"} {
		if strings.Contains(got, bad) {
			t.Errorf("unsafe %q in:\n%s", bad, got)
		}
	}
	if !strings.Contains(got, "(https://github.com/o/r/runs/2%29%7Cx)") {
		t.Errorf("github link not kept and escaped:\n%s", got)
	}
}

func TestHumanApprovedNeedsTrustedAssociation(t *testing.T) {
	for assoc, want := range map[string]bool{"OWNER": true, "MEMBER": true, "COLLABORATOR": true, "CONTRIBUTOR": false, "NONE": false, "": false} {
		c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[{"state":"APPROVED","commit_id":"abc","author_association":"` + assoc + `","user":{"login":"rando"}}]`))
		})
		if got := humanApproved(context.Background(), c, "o/r", "7", "abc"); got != want {
			t.Errorf("association %q approved=%v, want %v", assoc, got, want)
		}
	}
}
