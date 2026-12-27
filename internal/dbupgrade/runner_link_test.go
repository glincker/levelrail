package dbupgrade

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

func TestFailedUpgradeNoticeLinksAndMasks(t *testing.T) {
	const secret = "upgrade-notice-secret-value"
	secretmask.Add(secret)
	for _, tc := range []struct{ base, link string }{
		{"https://dash.example.test/", "https://dash.example.test/databases/main/upgrades"},
		{"", ""},
	} {
		n := &fakeNotifier{}
		r := &Runner{Notifier: n, DashboardURL: func(context.Context) string { return tc.base }}
		run := &store.DBUpgradeRun{DatabaseName: "main", State: store.DBUpgradeStateFailed, Notify: []string{"chn_1"}}
		r.notify(t.Context(), run, "Database main upgrade failed: "+secret)

		if len(n.sent) != 1 || strings.Contains(n.sent[0], secret) {
			t.Fatalf("sent = %v", n.sent)
		}
		if strings.Contains(n.sent[0], "Fix it:") != (tc.link != "") || !strings.Contains(n.sent[0], tc.link) {
			t.Fatalf("notice = %q, want link %q", n.sent[0], tc.link)
		}
	}
}
