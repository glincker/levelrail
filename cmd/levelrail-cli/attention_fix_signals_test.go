package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/attention"
)

// fixCase is one item run with --yes, --dry-run and no flag. writes lists the POSTs and DELETEs of a --yes run.
type fixCase struct {
	id string
	// planned are writes made while planning, which also happen without a yes.
	planned, writes []string
	confirm         bool
}

func runFixCases(t *testing.T, routes map[string]string, cases []fixCase) {
	t.Helper()
	for _, tc := range cases {
		for _, extra := range []string{"--yes", "--dry-run", ""} {
			t.Run(tc.id+" "+extra, func(t *testing.T) {
				var seen []string
				url := actionServer(t, routes, &seen)
				args := []string{"attention", "fix", tc.id, "--api-url", url, "--token", "t"}
				if extra != "" {
					args = append(args, extra)
				}
				code, _, errOut := runCLI(args...)
				got := slices.DeleteFunc(slices.Clone(seen), func(s string) bool { return strings.HasPrefix(s, "GET ") })
				refused := extra == "" && tc.confirm
				if (code == exitOK) == refused {
					t.Fatalf("code %d err %q", code, errOut)
				}
				want := slices.Clone(tc.planned)
				if extra != "--dry-run" && !refused {
					want = append(want, tc.writes...)
				}
				if !slices.Equal(got, want) {
					t.Fatalf("writes %v, want %v", got, want)
				}
			})
		}
	}
}

func TestAttentionFixSignalKinds(t *testing.T) {
	const keep = "POST /api/v1/images/keep"
	routes := map[string]string{
		"GET /api/v1/attention/feed": `{"items":[
{"id":"webhook_silent:web","kind":"webhook_silent","subject":"web","severity":"warning","params":{"app":"web"}},
{"id":"forced_stop:web","kind":"forced_stop","subject":"web","severity":"warning","params":{"app":"web"}},
{"id":"log_archive_failing:web","kind":"log_archive_failing","subject":"web","severity":"warning","params":{"app":"web"}},
{"id":"image_gone:web","kind":"image_gone","subject":"web","severity":"warning","params":{"app":"web","kept":"false"}},
{"id":"image_gone:old","kind":"image_gone","subject":"old","severity":"warning","params":{"app":"old","kept":"true"}}]}`,
		"POST /api/v1/apps/web/git-source/webhook/register": `{}`,
		"GET /api/v1/apps/web/stops":                        `{"app":"web","state":"forced","revision":"r1","fix":{"field":"init","from":"off","to":"on"}}`,
		"POST /api/v1/apps/web/stops/fix":                   `{"app":"web"}`,
		"GET /api/v1/log-archive/policies":                  `[{"app_name":"web","target_id":"t1","enabled":true}]`,
		"POST /api/v1/log-archive/dump":                     `{"id":"r1"}`,
		keep:                                                `{"state":"done","plan_hash":"h","items":[{"app":"web","image":"web:1","status":"planned"}]}`,
	}
	runFixCases(t, routes, []fixCase{
		{id: "webhook_silent:web", writes: []string{"POST /api/v1/apps/web/git-source/webhook/register"}},
		{id: "forced_stop:web", writes: []string{"POST /api/v1/apps/web/stops/fix"}, confirm: true},
		{id: "log_archive_failing:web", writes: []string{"POST /api/v1/log-archive/dump"}},
		{id: "image_gone:web", planned: []string{keep}, writes: []string{keep}, confirm: true},
		{id: "image_gone:old"},
	})
}

func TestAttentionFixNewKindsStayOutOfAll(t *testing.T) {
	for _, kind := range []string{
		attention.KindWebhookSilent, attention.KindForcedStop, attention.KindLogArchiveFailing, attention.KindImageGone,
		attention.KindScheduleFailing, attention.KindSQLScheduleFailing, attention.KindPipelineSyncFailing,
		attention.KindBucketExpiryFailing, attention.KindBackupVerifyFailed, "backup_recovery_rehearsal",
		attention.KindSelfUpgradeFailed, attention.KindDatabaseCollation, attention.KindDatabaseCopyBroken,
		attention.KindResourceAdvice,
	} {
		if slices.Contains(fixAllKinds, kind) {
			t.Errorf("%s must not run under --all", kind)
		}
	}
}
