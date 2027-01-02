package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/attention"
)

func TestAttentionFixOneCallKinds(t *testing.T) {
	feed := `{"items":[
{"id":"build_queue_paused:builds","kind":"build_queue_paused","subject":"builds","severity":"warning"},
{"id":"sql_schedule_paused:s1","kind":"sql_schedule_paused","subject":"pg","severity":"warning","params":{"database":"pg","schedule_id":"s1","reason":"access"}},
{"id":"sql_schedule_paused:s2","kind":"sql_schedule_paused","subject":"pg","severity":"warning","params":{"database":"pg","schedule_id":"s2","reason":"unsure"}},
{"id":"plugin_down:dns","kind":"plugin_down","subject":"dns","severity":"warning"},
{"id":"status_webhook_paused:w1","kind":"status_webhook_paused","subject":"w1","severity":"warning"},
{"id":"notification_channel_failing:c1","kind":"notification_channel_failing","subject":"c1","severity":"warning"},
{"id":"external_app_down:blog","kind":"external_app_down","subject":"blog","severity":"warning","params":{"app":"blog"}}]}`
	routes := map[string]string{
		"GET /api/v1/attention/feed":                        feed,
		"GET /api/v1/builds/queue":                          `{"state":"paused","actor":"dana"}`,
		"POST /api/v1/builds/queue/resume":                  `{"state":"running"}`,
		"POST /api/v1/databases/pg/sql-schedules/s1/resume": `{"id":"s1"}`,
		"POST /api/v1/plugins/dns/restart":                  `{"name":"dns"}`,
		"POST /api/v1/status-page/webhooks/w1/resume":       `{"id":"w1"}`,
		"POST /api/v1/notification-channels/c1/test":        `{}`,
		"POST /api/v1/external-apps/blog/start":             `{"name":"blog"}`,
	}
	for _, tc := range []struct {
		id, post string
		confirm  bool
	}{
		{"build_queue_paused:builds", "POST /api/v1/builds/queue/resume", true},
		{"sql_schedule_paused:s1", "POST /api/v1/databases/pg/sql-schedules/s1/resume", true},
		{"sql_schedule_paused:s2", "", false},
		{"plugin_down:dns", "POST /api/v1/plugins/dns/restart", true},
		{"status_webhook_paused:w1", "POST /api/v1/status-page/webhooks/w1/resume", false},
		{"notification_channel_failing:c1", "POST /api/v1/notification-channels/c1/test", false},
		{"external_app_down:blog", "POST /api/v1/external-apps/blog/start", false},
	} {
		for _, extra := range []string{"--yes", "--dry-run", ""} {
			t.Run(tc.id+" "+extra, func(t *testing.T) {
				var seen []string
				url := actionServer(t, routes, &seen)
				args := []string{"attention", "fix", tc.id, "--api-url", url, "--token", "t"}
				if extra != "" {
					args = append(args, extra)
				}
				code, _, errOut := runCLI(args...)
				writes := slices.DeleteFunc(slices.Clone(seen), func(s string) bool { return !strings.HasPrefix(s, "POST ") })
				refused := extra == "" && tc.confirm
				if (code == exitOK) == refused {
					t.Fatalf("code %d err %q", code, errOut)
				}
				var want []string
				if extra != "--dry-run" && !refused && tc.post != "" {
					want = []string{tc.post}
				}
				if !slices.Equal(writes, want) {
					t.Fatalf("writes %v, want %v", writes, want)
				}
			})
		}
	}
}

func TestAttentionFixOneCallKindsStayOutOfAll(t *testing.T) {
	for _, kind := range []string{
		attention.KindBuildQueuePaused, attention.KindSQLSchedulePaused, attention.KindPluginDown,
		attention.KindStatusWebhookPaused, attention.KindNotificationChannelFailing, attention.KindExternalAppDown,
	} {
		if slices.Contains(fixAllKinds, kind) {
			t.Errorf("%s must not run under --all", kind)
		}
	}
}

func TestAttentionFixPlanCannotDriveATerminal(t *testing.T) {
	var seen []string
	url := actionServer(t, map[string]string{"GET /api/v1/attention/feed": `{"items":[{"id":"sql_schedule_paused:s1","kind":"sql_schedule_paused",
"subject":"pg","severity":"warning","params":{"database":"pg","schedule_id":"s1","name":"\u001b]0;title\u0007\u001b[2Jnightly"}}]}`}, &seen)
	code, _, errOut := runCLI("attention", "fix", "sql_schedule_paused:s1", "--dry-run", "--api-url", url, "--token", "t")
	if code != exitOK || !strings.Contains(errOut, "nightly") || strings.ContainsAny(errOut, "\x1b\x07") {
		t.Fatalf("code %d err %q", code, errOut)
	}
}
