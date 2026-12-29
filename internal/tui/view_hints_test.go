package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestHintLineNamesActions(t *testing.T) {
	m := newTestModel(t, newFake(), false)
	m.w = 80
	got := ansi.Strip(m.hintLine())
	for _, want := range []string{"r restart", "d deploy", "b rollback", "x stop", "o start", "s scale", "e env", "? help", "q quit"} {
		if !strings.Contains(got, want) {
			t.Errorf("hint %q missing %q", got, want)
		}
	}
	if width(got) > m.w {
		t.Errorf("hint is %d wide, want at most %d", width(got), m.w)
	}
}

func TestHintLineWithoutAppContext(t *testing.T) {
	m, _ := press(newTestModel(t, newFake(), false), "2")
	got := ansi.Strip(m.hintLine())
	for _, app := range []string{"d deploy", "b rollback", "s scale", "e env"} {
		if strings.Contains(got, app) {
			t.Errorf("databases view must not advertise app actions: %q", got)
		}
	}
}

func TestHintLineReadOnly(t *testing.T) {
	m := newTestModel(t, newFake(), true)
	if got := ansi.Strip(m.hintLine()); strings.Contains(got, "deploy") || !strings.Contains(got, "q quit") {
		t.Errorf("read-only hint = %q", got)
	}
}
