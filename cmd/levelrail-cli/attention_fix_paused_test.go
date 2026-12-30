package main

import (
	"slices"
	"strings"
	"testing"
)

func TestAttentionFixPausedAndBackground(t *testing.T) {
	item := func(kind, params string) string {
		return `{"items":[{"id":"` + kind + `:x","kind":"` + kind + `","subject":"web","severity":"warning","params":{` + params + `}}]}`
	}
	for name, tc := range map[string]struct {
		kind, params string
		routes       map[string]string
		write        string
		confirm      bool
	}{
		"monitor": {
			"monitor_paused", `"monitor_id":"m1"`,
			map[string]string{"PATCH /api/v1/monitors/m1": `{}`},
			"PATCH /api/v1/monitors/m1", true,
		},
		"backup": {
			"backup_paused", `"source":"database","database":"pg"`,
			map[string]string{"POST /api/v1/databases/pg/backup-schedule/resume": `{}`},
			"POST /api/v1/databases/pg/backup-schedule/resume", true,
		},
		"task": {
			"task_disabled", `"app":"web","task_id":"t1"`,
			map[string]string{"POST /api/v1/apps/web/jobs/t1/enable": `{}`},
			"POST /api/v1/apps/web/jobs/t1/enable", true,
		},
		"webhook": {
			"bucket_webhook_failing", `"bucket_id":"b1","webhook_id":"w1"`,
			map[string]string{"POST /api/v1/storage/buckets/b1/webhooks/w1/resend-failed": `{"queued":2}`},
			"POST /api/v1/storage/buckets/b1/webhooks/w1/resend-failed", false,
		},
		"sleep": {
			"sleep_schedule_failing", `"schedule_id":"s1"`,
			map[string]string{
				"GET /api/v1/sleep/schedules":         `[{"id":"s1","name":"night","last_result":"sleep: failed"}]`,
				"POST /api/v1/sleep/schedules/s1/run": `{"plan":{"items":[{"name":"web","status":"done"}]}}`,
			},
			"POST /api/v1/sleep/schedules/s1/run", true,
		},
		"rollback": {
			"errors_after_deploy", `"name":"web"`,
			map[string]string{
				"GET /api/v1/apps/web/rollback-targets":     `{"targets":[{"deploy_id":"d2","live":true,"last_live_at":"2026-01-02T00:00:00Z"},{"deploy_id":"d1","last_live_at":"2026-01-01T00:00:00Z"}]}`,
				"POST /api/v1/apps/web/deploys/d1/rollback": `{"deploy_id":"d3"}`,
			},
			"POST /api/v1/apps/web/deploys/d1/rollback", true,
		},
	} {
		tc.routes["GET /api/v1/attention/feed"] = item(tc.kind, tc.params)
		for _, extra := range []string{"--yes", "--dry-run", ""} {
			t.Run(name+" "+extra, func(t *testing.T) {
				var seen []string
				url := actionServer(t, tc.routes, &seen)
				args := []string{"attention", "fix", tc.kind + ":x", "--api-url", url, "--token", "t"}
				if extra != "" {
					args = append(args, extra)
				}
				code, _, errOut := runCLI(args...)
				writes := slices.DeleteFunc(slices.Clone(seen), func(s string) bool { return strings.HasPrefix(s, "GET ") })
				refused := extra == "" && tc.confirm
				if (code == exitOK) == refused {
					t.Fatalf("code %d err %q seen %v", code, errOut, seen)
				}
				var want []string
				if extra != "--dry-run" && !refused {
					want = []string{tc.write}
				}
				if !slices.Equal(writes, want) {
					t.Fatalf("writes %v, want %v", writes, want)
				}
			})
		}
	}
}
