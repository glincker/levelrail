package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func TestAlertTuning_DatabaseRuleNeedsDatabaseRead(t *testing.T) {
	f := newTuningFixture(t)
	f.saveRule(t, alerting.Rule{ID: "rule-db", Name: "orders size", Kind: alerting.KindThreshold, ResourceID: "database:orders", OwnerApp: "web",
		Metric: "db_size_bytes.orders", Comparator: alerting.GreaterThan, Threshold: 80, Enabled: true})
	f.fired(t, "rule-db", alerting.OutcomeSent, 12)
	u := storeUserWithAbilitiesForTest(t, f.db, "nodb@example.com", []string{AbilityRead, AbilityWrite})
	attachTestPolicy(t, f.db, "nodb-read", "Deny", AbilityRead, "database:orders", store.PrincipalTypeUser, u.ID)
	cookie := sessionCookieForTest(t, f.rt, u.ID)

	if _, ok := f.tuning(t, f.root, "?days=1")["rule-db"]; !ok {
		t.Fatal("root should see the database rule")
	}
	if row, ok := f.tuning(t, cookie, "?days=1")["rule-db"]; ok {
		t.Errorf("rule of an unreadable database listed: %+v", row)
	}
	for _, item := range []string{
		`{"rule_id":"rule-db","action":"set_limit","old":{"threshold":80},"new":{"threshold":90}}`,
		`{"rule_id":"rule-db","action":"remove","confirm_name":"orders size"}`,
	} {
		rec := apiDo(t, f.rt, cookie, http.MethodPost, "/api/v1/alert-history/tuning/apply", `{"items":[`+item+`]}`)
		var res applyTuningResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || len(res.Results) != 1 {
			t.Fatalf("apply = %d %s (%v)", rec.Code, rec.Body, err)
		}
		if got := res.Results[0]; got.Status != tuneNotFound || got.RuleName != "" {
			t.Errorf("apply = %+v, want not found", got)
		}
	}
	if rule, err := f.adb.GetRule(context.Background(), "rule-db"); err != nil || rule.Threshold != 80 {
		t.Errorf("rule = %+v, err = %v, want it unchanged", rule, err)
	}
}
