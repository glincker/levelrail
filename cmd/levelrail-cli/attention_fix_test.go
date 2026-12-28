package main

import (
	"strings"
	"testing"
)

func TestAttentionFix_DoctorNeedsYes(t *testing.T) {
	var seen []string
	fix := `{"id":"disk.reclaim","check_id":"disk_space","kind":"auto","risk":"safe","title":"Clean up","changes":[{"label":"old images"}],"attempts":[]}`
	url := actionServer(t, map[string]string{
		"GET /api/v1/system/doctor":               `{"checks":[{"name":"Disk","code":"disk_space","status":"fail","message":"full"}]}`,
		"GET /api/v1/fixes":                       `{"fixes":[` + fix + `]}`,
		"POST /api/v1/fixes/disk.reclaim/preview": fix,
		"POST /api/v1/fixes/disk.reclaim/apply":   `{"outcome":"fixed","detail":"freed"}`,
	}, &seen)
	args := []string{"attention", "fix", "doctor:Disk", "--api-url", url, "--token", "t"}

	code, _, errOut := runCLI(args...)
	if code == exitOK || !strings.Contains(errOut, "old images") || strings.Contains(strings.Join(seen, ","), "/apply") {
		t.Fatalf("without --yes: code %d err %q seen %v", code, errOut, seen)
	}
	code, out, errOut := runCLI(append(args, "--yes")...)
	if code != exitOK || !strings.Contains(out, "fixed: freed") {
		t.Fatalf("apply: code %d out %q err %q", code, out, errOut)
	}
	if code, _, _ = runCLI("attention", "fix", "doctor:Nope", "--api-url", url, "--token", "t"); code == exitOK {
		t.Fatal("an unknown id must be refused")
	}
}

func TestAttentionFix_DeletingFixNeedsItsOwnConfirm(t *testing.T) {
	var seen []string
	fix := `{"id":"disk.reclaim","check_id":"disk_space","kind":"auto","risk":"deletes","title":"Clean up","changes":[{"label":"Anonymous volumes"}],"attempts":[]}`
	url := actionServer(t, map[string]string{
		"GET /api/v1/system/doctor":               `{"checks":[{"name":"Disk","code":"disk_space","status":"fail","message":"full"}]}`,
		"GET /api/v1/fixes":                       `{"fixes":[` + fix + `]}`,
		"POST /api/v1/fixes/disk.reclaim/preview": fix,
		"POST /api/v1/fixes/disk.reclaim/apply":   `{"outcome":"fixed","detail":"freed"}`,
	}, &seen)
	applied := func() bool { return strings.Contains(strings.Join(seen, ","), "/apply") }

	_, out, errOut := runCLI("attention", "fix", "--all", "--yes", "--api-url", url, "--token", "t")
	if applied() || !strings.Contains(out, "deletes data") {
		t.Fatalf("--all must not delete: out %q err %q seen %v", out, errOut, seen)
	}
	code, _, errOut := runCLI("attention", "fix", "doctor:Disk", "--api-url", url, "--token", "t")
	if code == exitOK || applied() || !strings.Contains(errOut, "deletes data") {
		t.Fatalf("without --yes: code %d err %q seen %v", code, errOut, seen)
	}
	code, out, errOut = runCLI("attention", "fix", "doctor:Disk", "--yes", "--api-url", url, "--token", "t")
	if code != exitOK || !applied() {
		t.Fatalf("with --yes: code %d out %q err %q", code, out, errOut)
	}
}

func TestAttentionFix_Drill(t *testing.T) {
	feed := `{"items":[{"id":"restore_drill_failed:db1","kind":"restore_drill_failed","subject":"db1","severity":"warning"}]}`
	for name, tc := range map[string]struct {
		backups string
		started bool
	}{
		"runs the newest good backup": {`[{"id":"b2","status":"failed"},{"id":"b1","status":"succeeded"}]`, true},
		"refuses without one":         {`[{"id":"b2","status":"failed"}]`, false},
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			url := actionServer(t, map[string]string{
				"GET /api/v1/attention/feed":        feed,
				"GET /api/v1/databases/db1/backups": tc.backups,
				"POST /api/v1/backups/drills":       `{"id":"dr1"}`,
			}, &seen)
			code, out, errOut := runCLI("attention", "fix", "restore_drill_failed:db1", "--api-url", url, "--token", "t")
			started := strings.Contains(strings.Join(seen, ","), "POST /api/v1/backups/drills")
			if started != tc.started || (code == exitOK) != tc.started {
				t.Fatalf("code %d out %q err %q seen %v", code, out, errOut, seen)
			}
		})
	}
}

func TestAttentionFix_ScheduledTask(t *testing.T) {
	feed := func(exec string) string {
		return `{"items":[{"id":"scheduled_task_failing:t1","kind":"scheduled_task_failing","subject":"web","severity":"warning",` +
			`"params":{"app":"web","task_id":"t1","name":"nightly","failures":"3","exec":"` + exec + `"}}]}`
	}
	for name, tc := range map[string]struct {
		exec    string
		yes     bool
		started bool
	}{
		"runs once with --yes":  {"on", true, true},
		"refuses without --yes": {"on", false, false},
		"refuses with exec off": {"off", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			url := actionServer(t, map[string]string{
				"GET /api/v1/attention/feed":                   feed(tc.exec),
				"POST /api/v1/apps/web/jobs/t1/run":            `{"id":"t1","run_id":"r1"}`,
				"POST /api/v1/apps/web/scheduled-tasks/t1/run": `{"id":"t1","run_id":"r1"}`,
			}, &seen)
			args := []string{"attention", "fix", "scheduled_task_failing:t1", "--api-url", url, "--token", "t"}
			if tc.yes {
				args = append(args, "--yes")
			}
			code, out, errOut := runCLI(args...)
			started := strings.Contains(strings.Join(seen, ","), "/run")
			if started != tc.started || (code == exitOK) != tc.started {
				t.Fatalf("code %d out %q err %q seen %v", code, out, errOut, seen)
			}
		})
	}
}
