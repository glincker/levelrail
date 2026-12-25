package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// newTuningFixture gives web a CPU reading every 15 seconds with a short spike each half hour, and api none.
func newTuningFixture(t *testing.T) muteFixture {
	t.Helper()
	f := newMuteFixture(t)
	tdb, err := telemetry.Open(context.Background(), filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tdb.Close() })
	WithTelemetryQuerier(telemetry.NewLocalFederator(tdb))(f.rt)
	now := time.Now().UTC().Truncate(time.Second)
	var samples []telemetry.Sample
	for ago := 5 * time.Hour; ago > 0; ago -= 15 * time.Second {
		value := 20.0
		if ago%(30*time.Minute) > 27*time.Minute {
			value = 95
		}
		samples = append(samples, telemetry.Sample{ResourceID: "service:web", Metric: "cpu_percent", Timestamp: now.Add(-ago), Value: value})
	}
	if err := tdb.WriteSamples(context.Background(), samples); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f muteFixture) fired(t *testing.T, ruleID, outcome string, times int) {
	t.Helper()
	for i := range times {
		at := time.Now().Add(-time.Duration(times-i) * 10 * time.Minute)
		for n, event := range []string{alerting.EventFired, alerting.EventResolved} {
			if err := f.adb.RecordHistory(context.Background(), alerting.HistoryEntry{RuleID: ruleID, RuleName: ruleID, RuleKind: "threshold", ResourceID: ruleID,
				Event: event, Outcome: outcome, At: at.Add(time.Duration(n) * 3 * time.Minute)}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func (f muteFixture) tuning(t *testing.T, c *http.Cookie, query string) map[string]tuningRow {
	t.Helper()
	rec := apiDo(t, f.rt, c, http.MethodGet, "/api/v1/alert-history/tuning"+query, "")
	var res alertTuningResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("tuning = %d %s (%v)", rec.Code, rec.Body, err)
	}
	out := map[string]tuningRow{}
	for _, row := range res.Rows {
		out[row.RuleID] = row
	}
	return out
}

func TestAlertTuning_List(t *testing.T) {
	f := newTuningFixture(t)
	f.fired(t, "rule-web", alerting.OutcomeSent, 12)
	f.fired(t, "rule-offline", alerting.OutcomeSilenced, 4)
	f.silence(t, "sil_offline", alerting.SilenceMatcher{RuleIDs: []string{"rule-offline"}}, "someone")
	f.saveRule(t, alerting.Rule{ID: "rule-gone", Name: "gone", Kind: alerting.KindCrashloop, ResourceID: "service:deleted", Enabled: true})
	url := "https://hooks.example.com/x"
	f.saveRule(t, alerting.Rule{ID: "rule-web", Name: "rule-web", Kind: alerting.KindThreshold, ResourceID: "service:web", Metric: "cpu_percent",
		Comparator: alerting.GreaterThan, Threshold: 80, Enabled: true, NotifyURL: url, NotifyKind: alerting.NotifyGeneric})

	got := f.tuning(t, f.root, "?days=1")
	web := got["rule-web"]
	if web.Finding != "noisy" || web.Firings != 12 || web.MedianFiringSeconds != 180 || web.Outcomes["sent"] != 12 {
		t.Errorf("web = %+v, want noisy with 12 firings of 3 minutes", web)
	}
	if web.Suggestion == nil || web.Suggestion.ForDuration != "5m0s" || web.Suggestion.FiringsThen != 0 || !slices.Contains(web.Actions, "set_limit") {
		t.Errorf("web suggestion = %+v, actions %v, want a five minute wait", web.Suggestion, web.Actions)
	}
	if api := got["rule-api"]; api.Finding != "no_data" || api.Suggestion != nil || len(api.Actions) != 0 {
		t.Errorf("api = %+v, want no_data", api)
	}
	if off := got["rule-offline"]; off.Finding != "always_muted" || off.SilenceID != "sil_offline" || off.SilenceBroad || off.Testable {
		t.Errorf("offline = %+v, want always_muted with its silence", off)
	}
	if gone := got["rule-gone"]; gone.Finding != "target_gone" || !slices.Equal(gone.Actions, []string{"remove"}) {
		t.Errorf("gone = %+v, want target_gone", gone)
	}
	if got := f.tuning(t, f.scoped, "?days=1"); len(got) != 1 || got["rule-web"].RuleID == "" {
		t.Errorf("scoped rows = %+v, want only web's own rule", got)
	}
	if got := f.tuning(t, f.scoped, "?days=1&app=web"); len(got) != 1 || got["rule-web"].RuleID == "" {
		t.Errorf("scoped rows of web = %+v, want its rule", got)
	}
	if rec := apiDo(t, f.rt, f.scoped, http.MethodGet, "/api/v1/alert-history/tuning?app=api", ""); rec.Code != http.StatusNotFound {
		t.Errorf("app the caller cannot read = %d, want 404", rec.Code)
	}
	if rec := apiDo(t, f.rt, f.root, http.MethodGet, "/api/v1/alert-history/tuning?days=x", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad days = %d, want 400", rec.Code)
	}
}

func TestAlertTuning_Apply(t *testing.T) {
	f := newTuningFixture(t)
	apply := func(c *http.Cookie, dryRun bool, items string) applyTuningResponse {
		t.Helper()
		rec := apiDo(t, f.rt, c, http.MethodPost, "/api/v1/alert-history/tuning/apply", fmt.Sprintf(`{"dry_run":%t,"items":[%s]}`, dryRun, items))
		var res applyTuningResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("apply = %d %s (%v)", rec.Code, rec.Body, err)
		}
		return res
	}
	limit := func(id string) alerting.Limit {
		t.Helper()
		r, err := f.adb.GetRule(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		return alerting.RuleLimit(*r)
	}
	change := `{"rule_id":%q,"action":"set_limit","old":{"threshold":80},"new":{"threshold":90,"for_duration":"5m"}}`
	web, api, offline := fmt.Sprintf(change, "rule-web"), fmt.Sprintf(change, "rule-api"), fmt.Sprintf(change, "rule-offline")

	if res := apply(f.scoped, true, web); res.Results[0].Status != tuneWouldApply || limit("rule-web").Threshold != 80 {
		t.Errorf("dry run = %+v, limit %+v, want nothing saved", res, limit("rule-web"))
	}
	res := apply(f.scoped, false, web+","+api+","+offline)
	if res.Applied != 1 || res.Results[0].Status != tuneApplied || res.Results[1].Status != tuneNotFound || res.Results[2].Status != tuneNotFound {
		t.Errorf("scoped apply = %+v, want only web applied", res)
	}
	if limit("rule-web") != (alerting.Limit{Threshold: 90, ForDuration: 5 * time.Minute}) || limit("rule-api").Threshold != 80 {
		t.Errorf("limits = %+v, %+v", limit("rule-web"), limit("rule-api"))
	}
	if res := apply(f.member, false, api); res.Results[0].Status != tuneRefused {
		t.Errorf("member on a denied app = %+v, want refused", res)
	}
	if res := apply(f.root, false, web); res.Applied != 0 || res.Results[0].Status != tuneChanged || res.Results[0].Old.Threshold != 90 {
		t.Errorf("apply on a changed rule = %+v, want changed with the current limit", res)
	}
	undo := `{"rule_id":"rule-web","action":"set_limit","old":{"threshold":90,"for_duration":"5m0s"},"new":{"threshold":80}}`
	if res := apply(f.scoped, false, undo); res.Applied != 1 || limit("rule-web") != (alerting.Limit{Threshold: 80}) {
		t.Errorf("undo = %+v, limit %+v", res, limit("rule-web"))
	}

	if res := apply(f.scoped, false, `{"rule_id":"rule-web","action":"remove"}`); res.Results[0].Status != tuneInvalid {
		t.Errorf("remove without the name = %+v, want invalid", res)
	}
	f.silence(t, "sil_all", alerting.SilenceMatcher{Severities: []string{"critical"}}, "someone")
	end := `{"rule_id":"rule-web","action":"end_mute","silence_id":"sil_all"}`
	if res := apply(f.scoped, false, end); res.Applied != 0 || len(f.active(t)) != 1 {
		t.Errorf("scoped end of a broad mute = %+v, want it kept", res)
	}
	if res := apply(f.root, false, end); res.Applied != 1 || len(f.active(t)) != 0 {
		t.Errorf("root end of a broad mute = %+v", res)
	}
	if res := apply(f.scoped, false, `{"rule_id":"rule-web","action":"remove","confirm_name":"rule-web"}`); res.Applied != 1 {
		t.Errorf("confirmed remove = %+v", res)
	}
}

func TestAlertTuning_AgentLimitsAndAudit(t *testing.T) {
	f := newTuningFixture(t)
	ctx := context.Background()
	if err := f.db.UpdateAIControlSettings(ctx, "operate", []string{"dev"}, "test"); err != nil {
		t.Fatal(err)
	}
	for app, env := range map[string]string{"web": "env_dev", "api": "env_production"} {
		if err := f.db.SetServiceEnvironment(ctx, app, env); err != nil {
			t.Fatal(err)
		}
	}
	owner := storeUserWithAbilitiesForTest(t, f.db, "agent-owner@example.com", []string{AbilityRead, AbilityWrite})
	if err := f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok_agent", Name: "bot", AgentName: "bot", TokenHash: hashToken("agent-token"),
		Abilities: []string{AbilityRead, AbilityWrite}, OwnerUserID: owner.ID, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	f.token = "agent-token"

	change := `{"rule_id":%q,"action":"set_limit","old":{"threshold":80},"new":{"threshold":90}}`
	body := `{"items":[` + fmt.Sprintf(change, "rule-web") + "," + fmt.Sprintf(change, "rule-api") + `,{"rule_id":"rule-web","action":"remove","confirm_name":"rule-web"}]}`
	rec := f.byToken(http.MethodPost, "/api/v1/alert-history/tuning/apply", body)
	var res applyTuningResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("apply = %d %s (%v)", rec.Code, rec.Body, err)
	}
	var got []string
	for _, r := range res.Results {
		got = append(got, r.Status)
	}
	if !slices.Equal(got, []string{tuneApplied, tuneRefused, tuneRefused}) {
		t.Errorf("agent results = %v, want only the dev app changed and no removal", got)
	}
	for app, want := range map[string]int{"web": http.StatusCreated, "api": http.StatusForbidden} {
		if rec := f.byToken(http.MethodPost, "/api/v1/alert-silences", `{"matchers":{"apps":["`+app+`"]},"duration":"1h"}`); rec.Code != want {
			t.Errorf("agent silence on %s = %d %s, want %d", app, rec.Code, rec.Body, want)
		}
	}

	entries, err := f.db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{AgentName: "bot"})
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]int{}
	for _, e := range entries {
		rows[e.Path] = e.StatusCode
	}
	if rows["/api/v1/apps/web/alerts/rule-web/set_limit"] != http.StatusOK || rows["/api/v1/apps/api/alerts/rule-api/set_limit"] != http.StatusForbidden {
		t.Errorf("audit rows = %v, want one per rule", rows)
	}
}

func TestBacktestAlertRule(t *testing.T) {
	f := newTuningFixture(t)
	backtest := func(c *http.Cookie, app, query string) (backtestResource, int) {
		t.Helper()
		rec := apiDo(t, f.rt, c, http.MethodGet, "/api/v1/apps/"+app+"/alerts/rule-"+app+"/backtest?"+query, "")
		var res backtestResource
		_ = json.Unmarshal(rec.Body.Bytes(), &res)
		return res, rec.Code
	}
	got, code := backtest(f.scoped, "web", "days=1&for=10m")
	if code != http.StatusOK || !got.Testable || got.Current.Count == 0 || got.Candidate.Count != 0 || len(got.Points) == 0 || len(got.Points) > maxBacktestPoints {
		t.Errorf("backtest = %d %+v, want firings now and none with a ten minute wait", code, got)
	}
	if got, code := backtest(f.root, "api", "threshold=50"); code != http.StatusOK || got.Testable || got.Reason == "" || got.Current != nil {
		t.Errorf("no readings = %d %+v, want it to say it cannot be tested", code, got)
	}
	if _, code := backtest(f.scoped, "api", ""); code != http.StatusForbidden && code != http.StatusNotFound {
		t.Errorf("another app's rule = %d, want no access", code)
	}
	if _, code := backtest(f.root, "web", "threshold=NaN"); code != http.StatusBadRequest {
		t.Errorf("NaN = %d, want 400", code)
	}
}

func TestAlertTuning_NoSuggestionAfterACrash(t *testing.T) {
	f := newTuningFixture(t)
	f.fired(t, "rule-web", alerting.OutcomeSent, 12)
	ctx, stopped, killed := context.Background(), 0, 137
	event := store.RestartEvent{ServiceName: "web", Container: "web-1", At: time.Now().Add(-2 * time.Hour), ExitCode: &stopped}
	if err := f.db.AddRestartEvent(ctx, event, 100); err != nil {
		t.Fatal(err)
	}
	if web := f.tuning(t, f.root, "?days=1")["rule-web"]; web.Finding != "no_channel" || web.Suggestion == nil || !slices.Contains(web.Actions, "set_limit") {
		t.Errorf("web = %+v, want the missing channel and a suggestion after a normal restart", web)
	}
	event.At, event.ExitCode, event.OOMKilled = time.Now().Add(-time.Hour), &killed, true
	if err := f.db.AddRestartEvent(ctx, event, 100); err != nil {
		t.Fatal(err)
	}
	if web := f.tuning(t, f.root, "?days=1")["rule-web"]; web.Suggestion != nil || slices.Contains(web.Actions, "set_limit") {
		t.Errorf("web = %+v, want no suggestion after a memory kill", web)
	}
}

type countingRoutes struct {
	alertRouteStore
	routes, channels int
}

func (c *countingRoutes) ListAlertRoutes(context.Context) ([]store.AlertRoute, error) {
	c.routes++
	return []store.AlertRoute{{ID: "r1", Name: "default", Enabled: true}}, nil
}

func (c *countingRoutes) ListNotificationChannels(context.Context) ([]alerting.NotificationChannel, error) {
	c.channels++
	return nil, nil
}

func TestRouteSnapshotReadsOnce(t *testing.T) {
	f := newTuningFixture(t)
	src := &countingRoutes{alertRouteStore: f.db}
	snap, err := loadRouteSnapshot(context.Background(), src, src)
	if err != nil {
		t.Fatal(err)
	}
	check := &tuningCheck{rt: f.rt, routes: snap}
	for _, id := range []string{"a", "b", "c"} {
		if _, err := check.ruleIsRouted(context.Background(), alerting.Rule{ID: id, Kind: alerting.KindThreshold, ResourceID: "service:web"}); err != nil {
			t.Fatal(err)
		}
	}
	if src.routes != 1 || src.channels != 1 {
		t.Errorf("reads = %d routes, %d channels, want one each", src.routes, src.channels)
	}
}
