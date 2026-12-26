package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/attention"
)

func TestAttentionFixAll(t *testing.T) {
	feed := `{"items":[` +
		`{"id":"scheduled_task_failing:t1","kind":"scheduled_task_failing","subject":"web","severity":"warning","params":{"app":"web","task_id":"t1","name":"nightly","failures":"3","exec":"on"}},` +
		`{"id":"scheduled_task_failing:t2","kind":"scheduled_task_failing","subject":"api","severity":"warning","params":{"app":"api","task_id":"t2","name":"sync","failures":"2","exec":"off"}},` +
		`{"id":"restore_drill_failed:db1","kind":"restore_drill_failed","subject":"db1","severity":"warning"}]}`
	for name, tc := range map[string]struct {
		yes bool
		run int
	}{
		"plan changes nothing": {false, 0},
		"yes runs the fixable": {true, 1},
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			url := actionServer(t, map[string]string{
				"GET /api/v1/attention/feed":                   feed,
				"POST /api/v1/apps/web/jobs/t1/run":            `{"id":"t1","run_id":"r1"}`,
				"POST /api/v1/apps/web/scheduled-tasks/t1/run": `{"id":"t1","run_id":"r1"}`,
			}, &seen)
			args := []string{"attention", "fix", "--all", "--api-url", url, "--token", "t"}
			if tc.yes {
				args = append(args, "--yes")
			}
			if tc.yes {
				_, planned, _ := runCLI(args[:len(args)-1]...)
				_, hash, _ := strings.Cut(planned, "--plan ")
				args = append(args, "--plan", strings.TrimSpace(hash))
			}
			code, out, errOut := runCLI(args...)
			posts := 0
			for _, s := range seen {
				if strings.HasPrefix(s, "POST ") {
					posts++
				}
			}
			// The exec-off task fails without stopping the others.
			if posts != tc.run || code == exitOK || !strings.Contains(out, "scheduled_task_failing:t2  failed") ||
				!strings.Contains(out, "attention fix restore_drill_failed:db1") {
				t.Fatalf("code %d posts %d out %q err %q seen %v", code, posts, out, errOut, seen)
			}
		})
	}
}

func TestAttentionFixAllPlanAndSources(t *testing.T) {
	feed := `{"items":[` +
		`{"id":"scheduled_task_failing:t1","kind":"scheduled_task_failing","subject":"web","severity":"warning","params":{"app":"web","task_id":"t1","name":"nightly","failures":"3","exec":"on"}},` +
		`{"id":"maintenance_long:web/a.example.com","kind":"` + attention.KindMaintenanceLong + `","subject":"a.example.com","severity":"warning","params":{"app":"web"}}]}`
	var seen []string
	url := actionServer(t, map[string]string{"GET /api/v1/attention/feed": feed}, &seen)
	base := []string{"attention", "fix", "--all", "--api-url", url, "--token", "t"}
	for name, extra := range map[string][]string{
		"yes without a plan cannot prompt": {"--yes"},
		"wrong plan":                       {"--yes", "--plan", "000000000000"},
	} {
		code, _, errOut := runCLI(append(slices.Clone(base), extra...)...)
		if code == exitOK || !strings.Contains(errOut, "--plan") {
			t.Errorf("%s: code %d err %q", name, code, errOut)
		}
	}
	for _, s := range seen {
		if strings.HasPrefix(s, "POST ") || strings.HasPrefix(s, "DELETE ") {
			t.Errorf("changed something: %s", s)
		}
	}
	_, out, _ := runCLI(base...)
	if !strings.Contains(out, "not part of --all") {
		t.Errorf("maintenance must stay out of --all: %q", out)
	}

	url = actionServer(t, map[string]string{"GET /api/v1/attention/feed": `{"items":[]}`}, &seen)
	code, out, _ := runCLI("attention", "fix", "--all", "--api-url", url, "--token", "t")
	if code == exitOK || strings.Contains(out, "Nothing needs attention") || !strings.Contains(out, "list apps") {
		t.Fatalf("unread sources: code %d out %q", code, out)
	}
}
