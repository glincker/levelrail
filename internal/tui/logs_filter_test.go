package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestLogFilter(t *testing.T) {
	m := newTestModel(t, newFake(), false)
	m.screen = screenLogs
	m.logs = logsState{name: "api", follow: true, session: &logSession{id: 1, cancel: func() {}, ch: make(chan tea.Msg, 1)}}
	add := func(text string) {
		next, _ := m.Update(logLineMsg{id: 1, line: LogLine{Text: text}})
		m = next.(Model)
	}
	add("ERROR boom")
	add("fine")
	m, _ = press(m, "/", "e", "r", "r", "enter")
	add("another error")
	got := ansi.Strip(m.render())
	if !strings.Contains(got, "2 of 3 lines match") || strings.Contains(got, "fine") {
		t.Errorf("filtered view:\n%s", got)
	}
	m, _ = press(m, "esc")
	if m.screen != screenLogs || m.logs.filter != "" {
		t.Fatalf("first esc must clear the filter: screen=%d filter=%q", m.screen, m.logs.filter)
	}
	if m, _ = press(m, "esc"); m.screen == screenLogs {
		t.Error("second esc must leave the logs")
	}
}
