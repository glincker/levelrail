package diagnose

import (
	"fmt"
	"strings"
	"testing"
)

func TestGenericCrashQuotesLastLogLinesAndExitCode(t *testing.T) {
	var raw []string
	for i := 0; i < 30; i++ {
		raw = append(raw, fmt.Sprintf("odd line %d", i))
	}
	causes := Analyze(Input{Facts: Facts{HasExit: true, ExitCode: 3}, RecentLogLines: raw})
	if len(causes) != 1 || causes[0].Code != CauseCrashloopGeneric {
		t.Fatalf("want one generic crash cause, got %+v", causes)
	}
	ev := causes[0].Evidence
	if len(ev) != 1+crashTailLines {
		t.Fatalf("want exit code plus %d log lines, got %d", crashTailLines, len(ev))
	}
	if ev[0].Excerpt != "exit code 3" || ev[1].Excerpt != "odd line 10" || ev[len(ev)-1].Excerpt != "odd line 29" {
		t.Errorf("unexpected evidence: %+v", ev)
	}
}

func TestOOMExplanationPointsToResourceAdvisor(t *testing.T) {
	c := Analyze(Input{Facts: Facts{OOMKilled: true, HasExit: true, ExitCode: 137, MemoryBytes: 256 * mib}})
	if len(c) == 0 || !strings.Contains(c[0].Explanation, "/resource-advisor") {
		t.Fatalf("OOM cause should link the resource advisor: %+v", c)
	}
}

func TestCrashAtStartIsNotAHealthPathProblem(t *testing.T) {
	in := Input{RecentLogLines: []string{"Error: Cannot find module '/app/server.js'", "readiness probe failed: connection refused"}}
	res := Diagnose(in)
	if len(res.Causes) == 0 || res.Causes[0].Code != CauseCrashloopGeneric {
		t.Fatalf("want a crash cause, got %+v", res.Causes)
	}
	if len(res.Causes[0].Evidence) == 0 || !strings.Contains(res.Causes[0].Evidence[0].Excerpt, "Cannot find module") {
		t.Errorf("crash line not quoted: %+v", res.Causes[0].Evidence)
	}
	if strings.Contains(res.Explanation, "readiness health check") || strings.Contains(res.Suggestion, "health") {
		t.Errorf("health path advice for a crashed process: %q / %q", res.Explanation, res.Suggestion)
	}
}

func TestFailingRunStepIsNotADependencyFailure(t *testing.T) {
	in := Input{Attempt: &AttemptInput{Status: "failed", Error: "build: failed to solve: process \"/bin/sh -c cat /nonexistent\" did not complete successfully: exit code: 1"},
		RecentLogLines: []string{"cat: /nonexistent: No such file or directory", "ERROR: process \"/bin/sh -c cat /nonexistent\" did not complete successfully: exit code: 1"}}
	res := Diagnose(in)
	if strings.Contains(res.Explanation, "dependency installation") {
		t.Fatalf("plain RUN blamed on dependencies: %q", res.Explanation)
	}
	if !strings.Contains(res.Explanation, "cat /nonexistent") {
		t.Errorf("failing step not named: %q", res.Explanation)
	}
	found := false
	for _, s := range res.MatchedSignals {
		if strings.Contains(s.Excerpt, "No such file") {
			found = true
		}
	}
	if !found {
		t.Errorf("error line not quoted: %+v", res.MatchedSignals)
	}
}
