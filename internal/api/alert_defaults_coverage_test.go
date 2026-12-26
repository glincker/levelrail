package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
)

func TestDefaultAlertKindCoverage(t *testing.T) {
	t.Parallel()
	rt, _, adb := newTestRouterWithAlerting(t)
	ctx := context.Background()
	id, err := alerting.NewRuleID()
	if err != nil {
		t.Fatal(err)
	}
	rule := alerting.Rule{ID: id, Name: "down", Kind: alerting.KindMonitorDown, ResourceID: "service:web", Enabled: true}

	for _, tt := range []struct {
		name, url string
		notified  bool
	}{
		{"no destination", "", false},
		{"with destination", "https://example.com/hook", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rule.NotifyURL, rule.NotifyKind = tt.url, alerting.NotifyGeneric
			if err := adb.SaveRule(ctx, rule); err != nil {
				t.Fatal(err)
			}
			out := []defaultAlertResource{{Kind: string(alerting.KindMonitorDown)}}
			rt.addKindCoverage(ctx, out)
			if out[0].KindEnabled == nil || !*out[0].KindEnabled {
				t.Fatal("enabled rule not counted")
			}
			if *out[0].KindNotified != tt.notified {
				t.Fatalf("notified = %v, want %v", *out[0].KindNotified, tt.notified)
			}
		})
	}
}
