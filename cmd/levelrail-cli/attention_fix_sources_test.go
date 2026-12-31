package main

import (
	"slices"
	"strings"
	"testing"
)

func TestAttentionFixSourceKinds(t *testing.T) {
	routes := map[string]string{
		"GET /api/v1/attention/feed": `{"items":[
{"id":"pl","kind":"pipeline_failed","params":{"name":"web","runId":"r1"}},
{"id":"cb","kind":"service_backup_failed","params":{"source":"compose","app":"web","service":"db"}},
{"id":"mb","kind":"service_backup_failed","params":{"source":"mail","app":"mx"}},
{"id":"sf","kind":"stack_sync_failed","params":{"stack":"s"}},
{"id":"sp","kind":"stack_sync_pending","params":{"stack":"s"}},
{"id":"sa","kind":"stack_sync_pending","params":{"stack":"auto"}},
{"id":"ps","kind":"plugin_source_failing","params":{"source_id":"src"}}]}`,
		"POST /api/v1/apps/web/pipeline-runs/r1/rerun":         `{}`,
		"POST /api/v1/apps/web/compose-db-services/db/backups": `{}`,
		"POST /api/v1/mail/backups":                            `{}`,
		"GET /api/v1/stacks/s/sync":                            `{"config":{"apply":false},"status":{"pending":true,"counts":{"delete":2}}}`,
		"POST /api/v1/stacks/s/sync/refresh":                   `{}`,
		"GET /api/v1/stacks/auto/sync":                         `{"config":{"apply":true}}`,
		"POST /api/v1/plugin-marketplace/refresh":              `{}`,
	}
	for _, tc := range []struct{ id, write string }{
		{"pl", "POST /api/v1/apps/web/pipeline-runs/r1/rerun"},
		{"cb", "POST /api/v1/apps/web/compose-db-services/db/backups"},
		{"mb", "POST /api/v1/mail/backups"},
		{"sf", "POST /api/v1/stacks/s/sync/refresh"},
		{"sp", "POST /api/v1/stacks/s/sync/refresh"},
		{"sa", ""},
		{"ps", "POST /api/v1/plugin-marketplace/refresh"},
	} {
		var want []string
		if tc.write != "" {
			want = []string{tc.write}
		}
		code, _, errOut, writes := fixRun(t, routes, tc.id, "--yes")
		if code != exitOK || !slices.Equal(writes, want) {
			t.Errorf("%s: code %d writes %v err %q", tc.id, code, writes, errOut)
		}
		if tc.id == "sp" && !strings.Contains(errOut, "2 to delete") {
			t.Errorf("pending plan not shown: %q", errOut)
		}
		if _, _, _, writes := fixRun(t, routes, tc.id, "--dry-run"); len(writes) != 0 {
			t.Errorf("%s dry run wrote %v", tc.id, writes)
		}
	}
}
