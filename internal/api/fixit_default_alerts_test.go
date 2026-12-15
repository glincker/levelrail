package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/store"
)

func newDefaultAlertsRouter(t *testing.T) (*Router, *store.DB, *alerting.DB) {
	t.Helper()
	db := openTestDB(t)
	adb := newTestAlertingDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithFixit(db), WithAlertRules(adb))
	rt.fixit.host = func() fixit.HostEnv { return fixit.HostEnv{Mode: fixit.RunSystemd, Unit: "lr", TunPresent: true} }
	return rt, db, adb
}

func saveUserRule(t *testing.T, adb *alerting.DB, id string, kind alerting.Kind) {
	t.Helper()
	err := adb.SaveRule(context.Background(), alerting.Rule{ID: id, Name: "mine " + id, Kind: kind, ResourceID: "someapp", Enabled: true})
	if err != nil {
		t.Fatalf("save %s: %v", id, err)
	}
}

func TestFixitDefaultAlertsDetect(t *testing.T) {
	cases := []struct {
		name        string
		have        []alerting.Kind
		wantFailing bool
		wantChanges int
	}{
		{"none exist", nil, true, 4},
		{"some exist", []alerting.Kind{alerting.KindNodeOffline, alerting.KindDeployFailed}, true, 2},
		{"user cert_expiring covers the cert group", []alerting.Kind{alerting.KindCertExpiring}, true, 3},
		{"all exist", []alerting.Kind{alerting.KindNodeDiskSpace, alerting.KindNodeOffline, alerting.KindDeployFailed, alerting.KindCertExpiry}, false, 0},
		{"user rule of same kind", []alerting.Kind{alerting.KindNodeDiskSpace}, true, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, _, adb := newDefaultAlertsRouter(t)
			for i, k := range tc.have {
				saveUserRule(t, adb, "user"+string(rune('a'+i)), k)
			}
			a, err := rt.defaultAlertsFix().Detect(context.Background())
			if err != nil || a.Failing != tc.wantFailing || len(a.Changes) != tc.wantChanges {
				t.Fatalf("got failing=%v changes=%d err=%v, want %v %d", a.Failing, len(a.Changes), err, tc.wantFailing, tc.wantChanges)
			}
		})
	}
}

func TestFixitDefaultAlertsDetectWithoutAlerting(t *testing.T) {
	rt, _ := newFixitRouter(t)
	a, err := rt.defaultAlertsFix().Detect(context.Background())
	if err != nil || a.Failing {
		t.Fatalf("no alerting must not fail: %+v %v", a, err)
	}
}

func TestFixitDefaultAlertsRunIdempotentAndRecorded(t *testing.T) {
	rt, db, adb := newDefaultAlertsRouter(t)
	ctx := context.Background()
	saveUserRule(t, adb, "usernode", alerting.KindNodeOffline)
	f := rt.defaultAlertsFix()
	if err := f.Run(ctx, fixit.Input{Actor: "tester"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	rules, _ := adb.ListRules(ctx)
	if len(rules) != 4 {
		t.Fatalf("want 1 user rule plus 3 created, got %d", len(rules))
	}
	for _, r := range rules {
		if r.ID != "usernode" && (r.ChannelID != "" || r.NotifyURL != "" || !strings.HasPrefix(r.ID, "default-")) {
			t.Fatalf("created rule must be a plain default with no channel: %+v", r)
		}
	}
	if err := f.Run(ctx, fixit.Input{Actor: "tester"}); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if again, _ := adb.ListRules(ctx); len(again) != 4 {
		t.Fatalf("second run must create nothing, got %d rules", len(again))
	}
	rec, ok, err := db.GetFixitSetting(ctx, defaultAlertsCreatedKey)
	if err != nil || !ok || len(strings.Fields(rec)) != 3 || strings.Contains(rec, "usernode") {
		t.Fatalf("created ids not recorded exactly: %q %v %v", rec, ok, err)
	}
	// Reverting exactly the recorded ids leaves the user rule and makes the fix offer again.
	for _, id := range strings.Fields(rec) {
		if err := adb.DeleteRule(ctx, id); err != nil {
			t.Fatalf("delete %s: %v", id, err)
		}
	}
	if left, _ := adb.ListRules(ctx); len(left) != 1 || left[0].ID != "usernode" {
		t.Fatalf("revert must leave only the user rule: %+v", left)
	}
}

func TestFixitDefaultAlertsRoutes(t *testing.T) {
	a := newAuthzDenyActors(t)
	adb := newTestAlertingDB(t)
	WithAlertRules(adb)(a.rt)
	WithFixit(a.db)(a.rt)
	a.rt.fixit.host = func() fixit.HostEnv { return fixit.HostEnv{Mode: fixit.RunSystemd, Unit: "lr", TunPresent: true} }
	applyPath := "/api/v1/fixes/" + defaultAlertsFixID + "/apply"
	previewPath := "/api/v1/fixes/" + defaultAlertsFixID + "/preview"

	if rec := a.do(http.MethodPost, applyPath, "{}", nil, a.readTok, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("read token apply = %d", rec.Code)
	}
	if rec := a.do(http.MethodPost, applyPath, "{}", a.dev, "", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("non-root apply = %d", rec.Code)
	}
	if rec := a.do(http.MethodPost, "/api/v1/fixes/alerts.nope/apply", "{}", a.admin, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id = %d", rec.Code)
	}
	if rec := a.do(http.MethodPost, previewPath, "{}", nil, a.readTok, ""); rec.Code != http.StatusOK {
		t.Fatalf("read token preview = %d: %s", rec.Code, rec.Body)
	}

	rec := a.do(http.MethodPost, applyPath, "{}", a.admin, "", "")
	var res fixit.Result
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.Outcome != fixit.OutcomeFixed {
		t.Fatalf("root apply = %d %s", rec.Code, rec.Body)
	}
	rows, err := a.db.RecentFixitAttempts(context.Background(), defaultAlertsFixID, "alerts", 5)
	if err != nil || len(rows) != 1 || rows[0].Outcome != string(fixit.OutcomeFixed) {
		t.Fatalf("attempt row missing: %+v %v", rows, err)
	}
	rec = a.do(http.MethodPost, applyPath, "{}", a.admin, "", "")
	var again fixit.Result
	if json.Unmarshal(rec.Body.Bytes(), &again) != nil || again.Outcome != fixit.OutcomeSkipped {
		t.Fatalf("second apply must skip: %s", rec.Body)
	}
	a.assertNoSecrets(t)
}

type failingRuleLister struct{ AlertRules }

func (failingRuleLister) ListRules(context.Context) ([]alerting.Rule, error) {
	return nil, errors.New("db down")
}

func TestFixitDefaultAlertsDetectSurfacesReadError(t *testing.T) {
	rt, _, adb := newDefaultAlertsRouter(t)
	rt.alertRules = failingRuleLister{adb}
	if _, err := rt.defaultAlertsFix().Detect(context.Background()); err == nil {
		t.Fatal("a failed rule read must be an error, not healthy")
	}
}
