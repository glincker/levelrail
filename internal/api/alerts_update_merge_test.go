package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
)

func TestHandleUpdateAlertRule_KeepUnset(t *testing.T) {
	t.Parallel()
	seed := alerting.Rule{
		ID: "r1", Name: "high cpu", Kind: alerting.KindThreshold, ResourceID: "service:web",
		Metric: "cpu_percent", Comparator: alerting.GreaterThan, Threshold: 80, ForDuration: 2 * time.Minute,
		NotifyURL: "https://hooks.example.com/a", NotifyKind: "generic", Enabled: false,
		Severity: "critical", Labels: map[string]string{"team": "a"}, Runbook: "restart it",
	}
	cases := []struct {
		name, body string
		check      func(t *testing.T, r alerting.Rule)
	}{
		{"threshold only", `{"threshold":95}`, func(t *testing.T, r alerting.Rule) {
			if r.Threshold != 95 || r.Enabled || r.Name != "high cpu" || r.ForDuration != 2*time.Minute ||
				r.NotifyURL != seed.NotifyURL || r.Severity != "critical" || r.Labels["team"] != "a" || r.Runbook != "restart it" {
				t.Errorf("rule = %+v, want only the threshold changed", r)
			}
		}},
		{"explicit zero values", `{"enabled":true,"threshold":0,"for_duration":"","runbook":""}`, func(t *testing.T, r alerting.Rule) {
			if !r.Enabled || r.Threshold != 0 || r.ForDuration != 0 || r.Runbook != "" || r.Metric != "cpu_percent" {
				t.Errorf("rule = %+v, want the sent zero values applied", r)
			}
		}},
		{"notify url replaced", `{"notify_url":"https://hooks.example.com/b"}`, func(t *testing.T, r alerting.Rule) {
			if r.NotifyURL != "https://hooks.example.com/b" || r.NotifyKind != "generic" {
				t.Errorf("rule = %+v, want the new notify url", r)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rt, db, adb := newTestRouterWithAlerting(t)
			cookie := loginTestSession(t, rt, db)
			seedApp(t, db, "web")
			if err := adb.SaveRule(context.Background(), seed); err != nil {
				t.Fatalf("seed rule: %v", err)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/alerts/r1?keep_unset=true", tc.body))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			got, err := adb.GetRule(context.Background(), "r1")
			if err != nil {
				t.Fatalf("get rule: %v", err)
			}
			tc.check(t, *got)
		})
	}
}

func TestMergeAlertRule_Channel(t *testing.T) {
	t.Parallel()
	// A channel rule's notify fields are resolved from the channel and must never be written back.
	prev := alerting.Rule{ID: "r1", Name: "n", Kind: alerting.KindCertExpiry, ChannelID: "ch1", NotifyURL: "https://hooks.example.com/ch", NotifyKind: "slack", Enabled: true,
		SLO: &alerting.SLOConfig{Objective: alerting.SLOLatency, Target: 99, LatencyMs: 300}}
	for _, tc := range []struct{ name, body, channel string }{
		{"kept", `{"enabled":false}`, "ch1"},
		{"cleared", `{"channel_id":""}`, ""},
		{"changed", `{"channel_id":"ch2"}`, "ch2"},
		{"replaced by url", `{"notify_url":"https://hooks.example.com/x","notify_kind":"generic"}`, ""},
	} {
		got, err := mergeAlertRule(prev, []byte(tc.body))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got.ChannelID != tc.channel || got.NotifyURL == prev.NotifyURL {
			t.Errorf("%s: channel=%q notify=%q", tc.name, got.ChannelID, got.NotifyURL)
		}
	}
	got, err := mergeAlertRule(prev, []byte(`{"slo":{"target":99.5}}`))
	if err != nil || got.SLO == nil || got.SLO.Target != 99.5 || got.SLO.LatencyMs != 300 {
		t.Errorf("slo = %+v, err = %v, want only the target changed", got.SLO, err)
	}
}

func TestMergeAlertRuleKeepsOwnEnabledBehindPausedChannel(t *testing.T) {
	t.Parallel()
	prev := alerting.Rule{ID: "r1", Name: "cpu", ChannelID: "ch1", OwnEnabled: true, Enabled: false}
	for body, want := range map[string]bool{`{"name":"renamed"}`: true, `{"enabled":false}`: false} {
		got, err := mergeAlertRule(prev, []byte(body))
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if got.Enabled != want {
			t.Errorf("%s: enabled = %v, want %v", body, got.Enabled, want)
		}
	}
}
