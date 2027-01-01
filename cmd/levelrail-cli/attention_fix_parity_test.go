package main

import (
	"slices"
	"strings"
	"testing"

)

// parityRun runs one fix and returns the exit code, stderr and the writes sent.
func parityRun(t *testing.T, routes map[string]string, id string, extra ...string) (int, string, []string) {
	t.Helper()
	var seen []string
	url := actionServer(t, routes, &seen)
	args := append([]string{"attention", "fix", id, "--api-url", url, "--token", "t"}, extra...)
	code, _, errOut := runCLI(args...)
	writes := slices.DeleteFunc(seen, func(s string) bool { return strings.HasPrefix(s, "GET ") })
	return code, errOut, writes
}

func TestAttentionFixParity(t *testing.T) {
	feed := `{"items":[
{"id":"event_webhook_dead:w1","kind":"event_webhook_dead","subject":"w1"},
{"id":"event_webhook_dead:w2","kind":"event_webhook_dead","subject":"w2"},
{"id":"security_txt_expiry:a.test","kind":"security_txt_expiry","subject":"a.test","params":{"app":"web"}},
{"id":"security_txt_expiry:pgp.test","kind":"security_txt_expiry","subject":"pgp.test","params":{"app":"web"}}]}`
	routes := map[string]string{
		"GET /api/v1/attention/feed":                                  feed,
		"GET /api/v1/event-webhooks/w1/deliveries":                    `[{"id":"d2","state":"dead","created_at":"2"},{"id":"d1","state":"dead","created_at":"1"},{"id":"d0","state":"delivered","created_at":"0"}]`,
		"POST /api/v1/event-webhooks/w1/test":                         `{"ok":true}`,
		"POST /api/v1/event-webhook-deliveries/d1/replay":             `{"id":"d1"}`,
		"POST /api/v1/event-webhook-deliveries/d2/replay":             `{"id":"d2"}`,
		"GET /api/v1/event-webhooks/w2/deliveries":                    `[{"id":"d3","state":"dead","created_at":"1"}]`,
		"POST /api/v1/event-webhooks/w2/test":                         `{"ok":false,"status":500}`,
		"GET /api/v1/apps/web/domains/a.test/well-known":              `{"files":[{"kind":"security.txt","content":"Contact: mailto:a@a.test\nExpires: 2020-01-01T00:00:00Z\n"}]}`,
		"PUT /api/v1/apps/web/domains/a.test/well-known/security.txt": `{}`,
		"GET /api/v1/apps/web/domains/pgp.test/well-known":            `{"files":[{"kind":"security.txt","content":"-----BEGIN PGP SIGNED MESSAGE-----\nExpires: 2020-01-01T00:00:00Z\n"}]}`,
	}
	const replays = "POST /api/v1/event-webhooks/w1/test,POST /api/v1/event-webhook-deliveries/d1/replay,POST /api/v1/event-webhook-deliveries/d2/replay"
	for _, tc := range []struct {
		id      string
		writes  string // sent with --yes
		confirm bool   // refused without --yes
		fails   bool   // refused even with --yes
	}{
		{id: "event_webhook_dead:w1", writes: replays, confirm: true},
		{id: "event_webhook_dead:w2", writes: "POST /api/v1/event-webhooks/w2/test", confirm: true, fails: true},
		{id: "security_txt_expiry:a.test", writes: "PUT /api/v1/apps/web/domains/a.test/well-known/security.txt", confirm: true},
		{id: "security_txt_expiry:pgp.test", fails: true},
	} {
		for _, extra := range []string{"--yes", "--dry-run", ""} {
			t.Run(tc.id+" "+extra, func(t *testing.T) {
				var args []string
				if extra != "" {
					args = []string{extra}
				}
				code, errOut, writes := parityRun(t, routes, tc.id, args...)
				refused := extra == "" && tc.confirm
				wantFail := refused || (tc.fails && (extra == "--yes" || tc.writes == ""))
				if (code != exitOK) != wantFail {
					t.Fatalf("code %d err %q", code, errOut)
				}
				want := ""
				if extra != "--dry-run" && !refused {
					want = tc.writes
				}
				if got := strings.Join(writes, ","); got != want {
					t.Fatalf("writes = %q, want %q (%q)", got, want, errOut)
				}
			})
		}
	}
	_, errOut, _ := parityRun(t, routes, "security_txt_expiry:a.test", "--dry-run")
	if !strings.Contains(errOut, "2020-01-01T00:00:00Z") {
		t.Fatalf("plan lacks the old Expires value: %q", errOut)
	}
	for _, kind := range []string{kindSecurityTxtFix} {
		if slices.Contains(fixAllKinds, kind) {
			t.Fatalf("%s must need its own id", kind)
		}
	}
}
