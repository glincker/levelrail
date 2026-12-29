package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTabsFitNarrowTerminal(t *testing.T) {
	m := newTestModel(t, newFake(), false)
	m.w = 80
	for v := viewID(0); v < viewCount; v++ {
		m.view = v
		got := ansi.Strip(m.tabsLine())
		if width(got) > m.w {
			t.Errorf("view %d: tabs %d wide: %q", v, width(got), got)
		}
		if !strings.Contains(got, viewNames[v]) {
			t.Errorf("view %d: active name missing: %q", v, got)
		}
		for n := 1; n <= int(viewCount); n++ {
			if !strings.Contains(got, fmt.Sprint(n)) {
				t.Errorf("view %d: tab %d missing: %q", v, n, got)
			}
		}
	}
}

func TestHeaderDropsLeastImportantFirst(t *testing.T) {
	m := newTestModel(t, newFake(), false)
	m.w = 70
	got := ansi.Strip(m.headerLine())
	if width(got) > m.w || !strings.Contains(got, "ctx:default") || !strings.Contains(got, "incidents:1") {
		t.Errorf("header = %q", got)
	}
	if strings.Contains(got, "every ") {
		t.Errorf("refresh interval should drop first: %q", got)
	}
}
