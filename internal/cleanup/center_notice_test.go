package cleanup

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secretmask"
)

func TestFailureNoticeLinksAndMasks(t *testing.T) {
	const secret = "cleanup-notice-secret-value"
	secretmask.Add(secret)
	for _, tc := range []struct{ base, link string }{
		{"https://dash.example.test/", "https://dash.example.test/settings/cleanup"},
		{"", ""},
	} {
		tg := tgt("a.b", OriginExisting, 0)
		tg.err = errors.New("login failed with " + secret)
		h := newHarness(t, tg)
		h.set.ints["retention.a.b"] = 90
		h.c.cfg.DashboardURL = func(context.Context) string { return tc.base }
		_, _, _ = h.c.Run(t.Context(), "a.b", Request{Opts: RunOptions{Trigger: TriggerCLI}})

		if len(h.notes) != 1 || strings.Contains(h.notes[0], secret) || !strings.Contains(h.notes[0], "a.b") {
			t.Fatalf("notices = %v", h.notes)
		}
		if strings.Contains(h.notes[0], "Fix it:") != (tc.link != "") || !strings.Contains(h.notes[0], tc.link) {
			t.Fatalf("notice = %q, want link %q", h.notes[0], tc.link)
		}
		got, _ := h.data[0]["dashboard_url"].(string)
		reason, _ := h.data[0]["error"].(string)
		if got != tc.link || h.data[0]["resource_name"] != "a.b" || strings.Contains(reason, secret) {
			t.Fatalf("event data = %v", h.data[0])
		}
	}
}
