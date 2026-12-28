package tui

import (
	"strings"
	"testing"
)

func TestDeployDiagnosisExplainsFailure(t *testing.T) {
	api := newFake()
	api.diag = Diagnosis{
		Explanation: "port \x1b[31mmismatch",
		Suggestion:  "listen on 8080",
		Fixes:       []FixRow{{N: 1, Label: "set port", Kind: "patch", Redeploy: true}},
	}
	m := newTestModel(t, api, false)
	m.h = 40
	m, cmd := press(m, "3", "enter")
	if m.screen != screenDeploy || cmd == nil {
		t.Fatalf("screen=%d cmd=%v, want deploy screen with a fetch", m.screen, cmd)
	}
	next, _ := m.Update(cmd())
	m = next.(Model)
	body := strings.Join(m.detailLines(), "\n")
	for _, want := range []string{"port mismatch", "listen on 8080", "lr apps diagnose web --deploy d-web-new --apply-fix 1 --redeploy"} {
		if !strings.Contains(body, want) {
			t.Errorf("body misses %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "\x1b[31m") {
		t.Error("server escape reached the screen")
	}
}

func TestConfirmedRestartFollowsLogs(t *testing.T) {
	m := newTestModel(t, newFake(), false)
	m, _ = press(m, "r")
	m = typeText(m, "api")
	m, cmd := press(m, "enter")
	next, _ := m.Update(cmd())
	m = next.(Model)
	defer m.stopLogs()
	if m.screen != screenLogs || m.logs.name != "api" {
		t.Fatalf("screen=%d logs=%q, want api logs", m.screen, m.logs.name)
	}
}
