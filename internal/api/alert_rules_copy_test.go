package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func TestAlertRulesCopy(t *testing.T) {
	t.Parallel()
	rt, db, adb := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	seedApp(t, db, "api")
	ctx := context.Background()
	for _, r := range []alerting.Rule{
		{ID: "cpu", Name: "High CPU", Kind: alerting.KindThreshold, ResourceID: "service:web", Metric: "cpu_percent", Comparator: alerting.GreaterThan, Threshold: 90, Enabled: true},
		{ID: "vol", Name: "Volume backup", Kind: alerting.KindBackupMissing, ResourceID: "service:web", BackupServiceName: "web", BackupVolumeName: "data", Enabled: true},
	} {
		if err := adb.SaveRule(ctx, r); err != nil {
			t.Fatalf("seed rule: %v", err)
		}
	}

	run := func(body string) copyAlertRulesResponse {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/alerts/copy", body))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var out copyAlertRulesResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	count := func() int {
		rules, err := adb.ListRulesForResource(ctx, "service:api")
		if err != nil {
			t.Fatal(err)
		}
		return len(rules)
	}

	for _, tt := range []struct {
		name      string
		body      string
		added     []string
		skipped   int
		wantRules int
	}{
		{"preview saves nothing", `{"targets":["api"],"dry_run":true}`, []string{"High CPU"}, 1, 0},
		{"apply copies", `{"targets":["api","web"]}`, []string{"High CPU"}, 1, 1},
		{"second run adds nothing", `{"targets":["api"]}`, []string{}, 2, 1},
	} {
		out := run(tt.body)
		if len(out.Results) != 1 {
			t.Fatalf("%s: results = %+v", tt.name, out.Results)
		}
		got := out.Results[0]
		if !slices.Equal(got.Added, tt.added) || len(got.Skipped) != tt.skipped || count() != tt.wantRules {
			t.Errorf("%s: got %+v with %d rules", tt.name, got, count())
		}
	}

	if got := run(`{"targets":["ghost"]}`).Results[0]; got.Status != bulkStatusNotFound {
		t.Errorf("unknown target status = %q", got.Status)
	}
}

func TestAlertRulesCopy_CallerWithoutSourceWriteIsRefused(t *testing.T) {
	t.Parallel()
	rt, db, adb := newTestRouterWithAlerting(t)
	seedApp(t, db, "web")
	seedApp(t, db, "api")
	ctx := context.Background()
	if err := adb.SaveRule(ctx, alerting.Rule{ID: "cpu", Name: "High CPU", Kind: alerting.KindThreshold, ResourceID: "service:web", Metric: "cpu_percent", Comparator: alerting.GreaterThan, Threshold: 90, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	// Write reaches every app but the source, where the caller may only read.
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "other", Name: "other", TokenHash: hashToken("tok-other"), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_src", Name: "src", Document: `{"Statement":[{"Effect":"Deny","Action":["write"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_src", "pol_src", store.PrincipalTypeToken, "other"); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/apps/web/alerts/copy", `{"targets":["api"]}`, "tok-other"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s, want 403", rec.Code, rec.Body.String())
	}
	rules, err := adb.ListRulesForResource(ctx, "service:api")
	if err != nil || len(rules) != 0 {
		t.Fatalf("rules = %+v, err %v, want none", rules, err)
	}
}

// secondSaveFails saves one rule and fails every later one.
type secondSaveFails struct {
	AlertRules
	saves int
}

func (s *secondSaveFails) SaveRule(ctx context.Context, r alerting.Rule) error {
	if s.saves++; s.saves > 1 {
		return errors.New("disk full")
	}
	return s.AlertRules.SaveRule(ctx, r)
}

// editedAfterLoad saves an admin edit right after the first load, as a concurrent request would.
type editedAfterLoad struct {
	AlertRules
	edit   alerting.Rule
	edited bool
}

func (s *editedAfterLoad) GetRule(ctx context.Context, id string) (*alerting.Rule, error) {
	r, err := s.AlertRules.GetRule(ctx, id)
	if err != nil || s.edited {
		return r, err
	}
	s.edited = true
	return r, s.SaveRule(ctx, s.edit)
}

func TestAlertRuleUpdate_ConcurrentEditIsKept(t *testing.T) {
	t.Parallel()
	rt, db, adb := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	if err := adb.SaveRule(t.Context(), actionRule("r1", alerting.ActionRestartApp)); err != nil {
		t.Fatal(err)
	}
	WithAlertRules(&editedAfterLoad{AlertRules: adb, edit: actionRule("r1", "")})(rt)
	rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/alerts/r1", actionRuleBody(alerting.ActionRestartApp))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, body = %s, want 409", rec.Code, rec.Body.String())
	}
	if got, err := adb.GetRule(t.Context(), "r1"); err != nil || got.Action != "" {
		t.Fatalf("rule = %+v, %v, want the admin edit kept", got, err)
	}
}

func copyToAPI(t *testing.T, rt *Router, cookie *http.Cookie) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/alerts/copy", `{"targets":["api"]}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestAlertRulesCopy_PartialSaveIsAudited(t *testing.T) {
	t.Parallel()
	rt, db, adb := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	seedApp(t, db, "api")
	for _, id := range []string{"a", "b"} {
		if err := adb.SaveRule(t.Context(), alerting.Rule{ID: id, Name: id, Kind: alerting.KindThreshold, ResourceID: "service:web", Metric: "cpu_percent", Comparator: alerting.GreaterThan, Threshold: 90, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	rt.alertRules = &secondSaveFails{AlertRules: adb}
	copyToAPI(t, rt, cookie)

	entries, err := db.ListAuditEntries(t.Context(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(entries, func(e store.AuditEntry) bool { return e.Path == "/api/v1/apps/api/bulk-alerts-copy" }) {
		t.Fatalf("no audit entry for the saved rule: %+v", entries)
	}
}

func TestAlertRulesCopy_PausedChannelKeepsRuleEnabled(t *testing.T) {
	t.Parallel()
	rt, db, adb := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	seedApp(t, db, "api")
	channel := alerting.NotificationChannel{ID: "chn_1", Name: "Paused", Kind: alerting.NotifyGeneric, NotifyURL: "https://example.com/hook"}
	if err := adb.SaveNotificationChannel(t.Context(), channel); err != nil {
		t.Fatal(err)
	}
	for id, enabled := range map[string]bool{"on": true, "off": false} {
		if err := adb.SaveRule(t.Context(), alerting.Rule{ID: id, Name: id, Kind: alerting.KindThreshold, ResourceID: "service:web", Metric: "cpu_percent", Comparator: alerting.GreaterThan, Threshold: 90, ChannelID: channel.ID, Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
	}
	copyToAPI(t, rt, cookie)

	rules, err := adb.ListRulesForResource(t.Context(), "service:api")
	if err != nil || len(rules) != 2 {
		t.Fatalf("rules = %+v, err %v", rules, err)
	}
	for _, r := range rules {
		if want := r.Name == "on"; r.OwnEnabled != want {
			t.Errorf("rule %s: own enabled = %v, want %v", r.Name, r.OwnEnabled, want)
		}
	}
}
