package main

import (
	"slices"
	"strings"
	"testing"
)

// runTypedConfirmCases checks items that need a typed database name, which --yes never replaces.
func runTypedConfirmCases(t *testing.T, routes map[string]string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		for _, extra := range []string{"--yes", "--dry-run", ""} {
			t.Run(id+" "+extra, func(t *testing.T) {
				var seen []string
				url := actionServer(t, routes, &seen)
				args := []string{"attention", "fix", id, "--api-url", url, "--token", "t"}
				if extra != "" {
					args = append(args, extra)
				}
				code, _, errOut := runCLI(args...)
				if (code == exitOK) != (extra == "--dry-run") {
					t.Fatalf("code %d err %q", code, errOut)
				}
				if slices.ContainsFunc(seen, func(s string) bool { return !strings.HasPrefix(s, "GET ") }) {
					t.Fatalf("wrote without the database name: %v", seen)
				}
			})
		}
	}
}

func TestAttentionFixRunKinds(t *testing.T) {
	routes := map[string]string{
		"GET /api/v1/attention/feed": `{"items":[
{"id":"schedule_failing:image","kind":"schedule_failing","subject":"web","severity":"warning","params":{"app":"web","source":"image_update"}},
{"id":"schedule_failing:restart","kind":"schedule_failing","subject":"web","severity":"warning","params":{"app":"web","source":"restart"}},
{"id":"schedule_failing:stop","kind":"schedule_failing","subject":"web","severity":"warning","params":{"app":"web","source":"stop"}},
{"id":"schedule_failing:start","kind":"schedule_failing","subject":"web","severity":"warning","params":{"app":"web","source":"start"}},
{"id":"schedule_failing:deploy","kind":"schedule_failing","subject":"web","severity":"warning","params":{"app":"web","source":"deploy"}},
{"id":"sql_schedule_failing:read","kind":"sql_schedule_failing","subject":"main","severity":"warning","params":{"database":"main","schedule_id":"s1"}},
{"id":"sql_schedule_failing:write","kind":"sql_schedule_failing","subject":"main","severity":"warning","params":{"database":"main","schedule_id":"s2"}},
{"id":"sql_schedule_failing:busy","kind":"sql_schedule_failing","subject":"main","severity":"warning","params":{"database":"main","schedule_id":"s3"}},
{"id":"pipeline_sync_failing:web","kind":"pipeline_sync_failing","subject":"web","severity":"warning","params":{"app":"web"}},
{"id":"bucket_expiry_failing:b1","kind":"bucket_expiry_failing","subject":"assets","severity":"warning","params":{"bucket_id":"b1"}},
{"id":"backup_verify_failed:main","kind":"backup_verify_failed","subject":"main","severity":"warning","params":{"database":"main","history_id":"h1"}},
{"id":"backup_recovery_rehearsal:failed","kind":"backup_recovery_rehearsal","subject":"dr","severity":"warning","params":{"state":"failed"}},
{"id":"backup_recovery_rehearsal:missed","kind":"backup_recovery_rehearsal","subject":"dr","severity":"warning","params":{"state":"missed"}}]}`,
		"POST /api/v1/apps/web/auto-update/check": `{}`,
		"POST /api/v1/apps/web/restart":           `{}`,
		"POST /api/v1/apps/web/stop":              `{}`,
		"POST /api/v1/apps/web/start":             `{}`,
		"GET /api/v1/databases/main/sql-schedules": `[
{"id":"s1","name":"count","sql":"SELECT 1","enabled":true},
{"id":"s2","name":"purge","sql":"DELETE FROM t","writes":true,"enabled":true},
{"id":"s3","name":"slow","sql":"SELECT 2","enabled":true,"last_run":{"status":"running"}}]`,
		"POST /api/v1/databases/main/sql-schedules/s1/run": `{}`,
		"POST /api/v1/apps/web/pipeline-sync":              `{}`,
		"POST /api/v1/storage/buckets/b1/lifecycle/run":    `{}`,
		"POST /api/v1/databases/main/backups/h1/verify":    `{}`,
		"POST /api/v1/system/control-plane-dr/gameday":     `{}`,
	}
	runFixCases(t, routes, []fixCase{
		{id: "schedule_failing:image", writes: []string{"POST /api/v1/apps/web/auto-update/check"}},
		{id: "schedule_failing:restart", writes: []string{"POST /api/v1/apps/web/restart"}, confirm: true},
		{id: "schedule_failing:stop", writes: []string{"POST /api/v1/apps/web/stop"}, confirm: true},
		{id: "schedule_failing:start", writes: []string{"POST /api/v1/apps/web/start"}},
		{id: "schedule_failing:deploy"},
		{id: "sql_schedule_failing:read", writes: []string{"POST /api/v1/databases/main/sql-schedules/s1/run"}},
		{id: "sql_schedule_failing:busy"},
		{id: "pipeline_sync_failing:web", writes: []string{"POST /api/v1/apps/web/pipeline-sync"}},
		{id: "bucket_expiry_failing:b1", writes: []string{"POST /api/v1/storage/buckets/b1/lifecycle/run"}, confirm: true},
		{id: "backup_verify_failed:main", writes: []string{"POST /api/v1/databases/main/backups/h1/verify"}},
		{id: "backup_recovery_rehearsal:failed", writes: []string{"POST /api/v1/system/control-plane-dr/gameday"}},
		{id: "backup_recovery_rehearsal:missed"},
	})
	runTypedConfirmCases(t, routes, "sql_schedule_failing:write")
}
