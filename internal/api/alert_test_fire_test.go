package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

type fakeRuleTester struct {
	err   error
	calls int
}

func (f *fakeRuleTester) SendTest(context.Context, alerting.NotifyKind, string) error { return nil }
func (f *fakeRuleTester) SendChannelTest(context.Context, alerting.NotificationChannel) error {
	return nil
}
func (f *fakeRuleTester) SendRuleTest(context.Context, alerting.Rule) error {
	f.calls++
	return f.err
}

func TestTestAlertRule(t *testing.T) {
	db := openTestDB(t)
	adb := newTestAlertingDB(t)
	tester := &fakeRuleTester{}
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db,
		WithAlertRules(adb), WithAlertNoise(adb), WithNotificationChannelTester(tester))
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	rule := alerting.Rule{ID: "tf1", Name: "cpu", Kind: alerting.KindThreshold, ResourceID: "service:web", Metric: "cpu", Comparator: alerting.GreaterThan, Enabled: true}
	if err := adb.SaveRule(ctx, rule); err != nil {
		t.Fatal(err)
	}
	post := func(id string) (int, alertTestResponse) {
		rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/alerts/"+id+"/test", "")
		var out alertTestResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	if code, out := post("tf1"); code != http.StatusOK || out.Outcome != "delivered" || !out.Test {
		t.Fatalf("delivered: %d %+v", code, out)
	}
	tester.err = alerting.ErrRuleTestNoChannel
	if _, out := post("tf1"); out.Outcome != "no_channel" {
		t.Fatalf("no channel: %+v", out)
	}
	tester.err = errors.New("boom")
	if _, out := post("tf1"); out.Outcome != "failed" || out.Reason != "boom" {
		t.Fatalf("failed: %+v", out)
	}

	got, err := adb.GetRule(ctx, "tf1")
	if err != nil || got.Firing || got.FiringSince != nil {
		t.Fatalf("test changed rule state: %+v %v", got, err)
	}
	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	audits := 0
	for _, e := range entries {
		if e.Action == AuditActionAlertTestFire {
			audits++
		}
	}
	if audits != 3 {
		t.Fatalf("audit rows = %d, want 3", audits)
	}

	if code, _ := post("tf1"); code != http.StatusTooManyRequests {
		t.Fatalf("4th test in a minute: status %d, want 429", code)
	}
	if code, _ := post("missing"); code != http.StatusNotFound {
		t.Fatalf("missing rule: status %d, want 404", code)
	}
}
