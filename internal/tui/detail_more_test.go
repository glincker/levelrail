package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestInfoDetails(t *testing.T) {
	for _, tc := range []struct{ tab, want string }{
		{"4", "lr nodes get n1"},
		{"5", "lr domains diagnose api.example.com"},
		{"7", "lr backups list main"},
	} {
		m, _ := press(newTestModel(t, newFake(), false), tc.tab, "enter")
		if m.screen != screenDetail {
			t.Fatalf("tab %s: screen = %d", tc.tab, m.screen)
		}
		if got := ansi.Strip(m.render()); !strings.Contains(got, tc.want) {
			t.Errorf("tab %s: missing %q in\n%s", tc.tab, tc.want, got)
		}
		m, _ = press(m, "l")
		if m.screen != screenDetail || !m.noticeErr {
			t.Errorf("tab %s: l must not open logs", tc.tab)
		}
		if m, _ = press(m, "esc"); m.screen != screenList {
			t.Errorf("tab %s: esc did not return", tc.tab)
		}
	}
}
