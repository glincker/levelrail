package alerting

import (
	"strings"
	"testing"
	"time"
)

func TestPlatformCrashloopAlertNamesTheApp(t *testing.T) {
	tr := NewRestartTracker()
	now := time.Now()
	for i := range 4 {
		tr.Observe("service:web", "web-0123abcd", now.Add(time.Duration(i-5)*time.Second))
	}
	r := Rule{ID: DefaultCrashloopRuleID, Name: "An app is crash looping", Kind: KindCrashloop, ResourceID: DefaultRuleResource, RestartCountThreshold: 3, RestartWindow: time.Minute}
	next, notice := EvaluateCrashloopAll(tr, r, 3, now)
	if !next.Firing || next.App() != "web" {
		t.Fatalf("firing=%v app=%q", next.Firing, next.App())
	}
	body := summaryBody(Event{Rule: next, BackupMissingNotice: notice})
	if !strings.Contains(body, "on service:web") || !strings.Contains(body, "App: web restarted 3 times") {
		t.Fatalf("body = %q", body)
	}
}
