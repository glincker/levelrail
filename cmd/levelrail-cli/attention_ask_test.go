package main

import (
	"io"
	"strings"
	"testing"
)

func fakeAnswerTerminal(t *testing.T, answer bool) *int {
	t.Helper()
	oldCan, oldAsk := terminalCanAnswer, askApply
	t.Cleanup(func() { terminalCanAnswer, askApply = oldCan, oldAsk })
	asked := 0
	terminalCanAnswer = func() bool { return true }
	askApply = func(io.Reader, io.Writer, string, bool, string) error {
		asked++
		if !answer {
			return newValidationError("cancelled")
		}
		return nil
	}
	return &asked
}

func TestAttentionFixAsksOnTerminal(t *testing.T) {
	routes := map[string]string{
		"GET /api/v1/attention/feed":                   `{"items":[{"id":"scheduled_task_failing:t1","kind":"scheduled_task_failing","subject":"web","severity":"warning","params":{"app":"web","task_id":"t1","name":"nightly","failures":"3","exec":"on"}}]}`,
		"POST /api/v1/apps/web/jobs/t1/run":            `{"id":"t1","run_id":"r1"}`,
		"POST /api/v1/apps/web/scheduled-tasks/t1/run": `{"id":"t1","run_id":"r1"}`,
	}
	for name, tc := range map[string]struct {
		answer  bool
		extra   []string
		asked   int
		started bool
	}{
		"yes":        {true, nil, 1, true},
		"no":         {false, nil, 1, false},
		"json":       {true, []string{"--json"}, 0, false},
		"dry run":    {true, []string{"--dry-run"}, 0, false},
		"--yes flag": {false, []string{"--yes"}, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			asked := fakeAnswerTerminal(t, tc.answer)
			var seen []string
			url := actionServer(t, routes, &seen)
			args := append([]string{"attention", "fix", "scheduled_task_failing:t1", "--api-url", url, "--token", "t"}, tc.extra...)
			code, _, errOut := runCLI(args...)
			started := strings.Contains(strings.Join(seen, ","), "/run")
			if *asked != tc.asked || started != tc.started {
				t.Fatalf("code %d asked %d err %q seen %v", code, *asked, errOut, seen)
			}
		})
	}
}

func TestAppsUpgradeAsksOnTerminal(t *testing.T) {
	const path = "/api/v1/apps/web/template-upgrade"
	for name, tc := range map[string]struct {
		plan    string
		answer  bool
		asked   int
		applied bool
	}{
		"yes":                  {`{"app_id":"web","has_changes":true}`, true, 1, true},
		"no":                   {`{"app_id":"web","has_changes":true}`, false, 1, false},
		"added capabilities":   {`{"app_id":"web","has_changes":true,"added_capabilities":["web:NET_ADMIN"]}`, true, 0, false},
		"blocked is not asked": {`{"app_id":"web","has_changes":true,"blockers":[{"code":"x"}]}`, true, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			asked := fakeAnswerTerminal(t, tc.answer)
			var seen []string
			url := actionServer(t, map[string]string{
				"GET " + path:             tc.plan,
				"POST " + path + "/apply": `{"app_id":"web","state":"watching"}`,
				"POST " + path:            `{"app_id":"web","state":"watching"}`,
			}, &seen)
			code, _, errOut := runCLI("apps", "upgrade", "web", "--no-wait", "--api-url", url, "--token", "t")
			applied := strings.Contains(strings.Join(seen, ","), "POST ")
			if *asked != tc.asked || applied != tc.applied {
				t.Fatalf("code %d asked %d err %q seen %v", code, *asked, errOut, seen)
			}
		})
	}
}
