package tui

import (
	"strings"
	"testing"
)

func alertModel(t *testing.T) Model {
	t.Helper()
	api := newFake()
	api.fast.Attention = []AttentionRow{
		{Severity: "critical", Kind: "database", Subject: "main", Title: "main is down", Action: "Start the database", Command: "lr db start main"},
		{Severity: "warning", Kind: "app_failing", Subject: "web", Title: "web is failing"},
	}
	return newTestModel(t, api, false)
}

func TestAlertOpensWithItsActionAndCommand(t *testing.T) {
	m, _ := press(alertModel(t), "6", "enter")
	got := m.render()
	for _, want := range []string{"main is down", "Start the database", "lr db start main"} {
		if !strings.Contains(got, want) {
			t.Errorf("alert detail lacks %q:\n%s", want, got)
		}
	}
}

func TestAppAlertStillReachesTheApp(t *testing.T) {
	m, _ := press(alertModel(t), "6", "j", "enter", "enter")
	if m.view != viewApps || m.screen != screenDetail || m.detailName != "web" {
		t.Errorf("view = %v screen = %v name = %q, want the web app", m.view, m.screen, m.detailName)
	}
}
