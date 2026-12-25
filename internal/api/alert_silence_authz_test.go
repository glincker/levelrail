package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/maintenance"
	"github.com/glincker/levelrail/internal/store"
)

type muteFixture struct {
	maintenanceFixture
	scoped *http.Cookie
	token  string
}

// newMuteFixture adds to web and api a user who cannot see api, and a write token with no limits on apps.
func newMuteFixture(t *testing.T) muteFixture {
	t.Helper()
	f := muteFixture{maintenanceFixture: newMaintenanceFixture(t), token: "mute-token"}
	WithAlertDefaults(f.adb)(f.rt)
	u := storeUserWithAbilitiesForTest(t, f.db, "scoped@example.com", []string{AbilityRead, AbilityWrite})
	for _, ability := range []string{AbilityRead, AbilityWrite} {
		attachTestPolicy(t, f.db, "scoped-"+ability, "Deny", ability, "app:api", store.PrincipalTypeUser, u.ID)
	}
	f.scoped = sessionCookieForTest(t, f.rt, u.ID)
	owner := storeUserWithAbilitiesForTest(t, f.db, "owner@example.com", []string{AbilityRead, AbilityWrite})
	if err := f.db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok_mute", Name: "mute", TokenHash: hashToken(f.token),
		Abilities: []string{AbilityRead, AbilityWrite}, OwnerUserID: owner.ID, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for id, resource := range map[string]string{"rule-web": "service:web", "rule-api": "service:api"} {
		f.saveRule(t, alerting.Rule{ID: id, Name: id, Kind: alerting.KindThreshold, ResourceID: resource, Metric: "cpu_percent", Comparator: alerting.GreaterThan, Threshold: 80, Enabled: true})
	}
	f.saveRule(t, alerting.Rule{ID: "rule-offline", Name: "offline", Kind: alerting.KindNodeOffline, ResourceID: "service:web", Enabled: true})
	return f
}

func (f muteFixture) saveRule(t *testing.T, r alerting.Rule) {
	t.Helper()
	if err := f.adb.SaveRule(context.Background(), r); err != nil {
		t.Fatal(err)
	}
}

func (f muteFixture) byToken(method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+f.token)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	return rec
}

func (f muteFixture) silence(t *testing.T, id string, m alerting.SilenceMatcher, by string) {
	t.Helper()
	now := time.Now()
	if err := f.adb.CreateSilence(context.Background(), alerting.Silence{ID: id, Matchers: m, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), CreatedAt: now, CreatedBy: by}); err != nil {
		t.Fatal(err)
	}
}

func TestMuteAccess_CreateSilence(t *testing.T) {
	f := newMuteFixture(t)
	f.saveRule(t, alerting.Rule{ID: "rule-deploys", Name: "deploys", Kind: alerting.KindDeployFailed, ResourceID: "service:web", Enabled: true})
	const yes, no = http.StatusCreated, http.StatusForbidden
	tests := []struct {
		name, matchers              string
		member, scoped, token, root int
	}{
		{"own app", `{"apps":["web"]}`, yes, yes, yes, yes},
		{"own app in other case", `{"apps":["WEB"]}`, yes, yes, yes, yes},
		{"own app narrowed", `{"apps":["web"],"severities":["info"]}`, yes, yes, yes, yes},
		{"app without write", `{"apps":["api"]}`, no, no, yes, yes},
		{"app without write in other case", `{"apps":["API"]}`, no, no, yes, yes},
		{"one of two without write", `{"apps":["web","api"]}`, no, no, yes, yes},
		{"unknown app", `{"apps":["ghost"]}`, no, no, no, yes},
		{"own rule", `{"rule_ids":["rule-web"]}`, yes, yes, yes, yes},
		{"rule without write", `{"rule_ids":["rule-api"]}`, no, no, yes, yes},
		{"rule for the whole server", `{"rule_ids":["rule-offline"]}`, no, no, no, yes},
		{"rule for the whole server filed under an own app", `{"rule_ids":["rule-deploys"]}`, no, no, no, yes},
		{"unknown rule", `{"rule_ids":["ghost"]}`, no, no, no, yes},
		{"severity", `{"severities":["critical"]}`, no, no, no, yes},
		{"kind", `{"kinds":["threshold"]}`, no, no, no, yes},
		{"node", `{"nodes":["edge-1"]}`, no, no, no, yes},
		{"label", `{"labels":{"team":"core"}}`, no, no, no, yes},
		{"metric", `{"kinds":["threshold"],"metrics":["cpu_percent"]}`, no, no, no, yes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"matchers":%s,"duration":"1h"}`, tt.matchers)
			for who, c := range map[string]struct {
				rec  *httptest.ResponseRecorder
				want int
			}{
				"member": {apiDo(t, f.rt, f.member, http.MethodPost, "/api/v1/alert-silences", body), tt.member},
				"scoped": {apiDo(t, f.rt, f.scoped, http.MethodPost, "/api/v1/alert-silences", body), tt.scoped},
				"token":  {f.byToken(http.MethodPost, "/api/v1/alert-silences", body), tt.token},
				"root":   {apiDo(t, f.rt, f.root, http.MethodPost, "/api/v1/alert-silences", body), tt.root},
			} {
				if c.rec.Code != c.want {
					t.Errorf("%s = %d %s, want %d", who, c.rec.Code, c.rec.Body, c.want)
				}
			}
		})
	}
}

func TestMuteAccess_ListAndEndSilence(t *testing.T) {
	f := newMuteFixture(t)
	f.silence(t, "sil_web", alerting.SilenceMatcher{Apps: []string{"web"}}, "someone")
	f.silence(t, "sil_api", alerting.SilenceMatcher{Apps: []string{"api"}}, "someone")
	f.silence(t, "sil_all", alerting.SilenceMatcher{Severities: []string{"critical"}}, "someone")

	list := func(c *http.Cookie) (map[string]silenceResource, string) {
		t.Helper()
		rec := apiDo(t, f.rt, c, http.MethodGet, "/api/v1/alert-silences", "")
		var rows []silenceResource
		if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("list = %d %s (%v)", rec.Code, rec.Body, err)
		}
		out := map[string]silenceResource{}
		for _, s := range rows {
			out[s.ID] = s
		}
		return out, rec.Header().Get(hiddenCountHeader)
	}
	if got, hidden := list(f.scoped); len(got) != 1 || !got["sil_web"].CanChange || hidden != "2" {
		t.Errorf("scoped list = %+v, hidden %q, want only the one for web and 2 hidden", got, hidden)
	}
	if got, hidden := list(f.root); len(got) != 3 || !got["sil_all"].Broad || got["sil_all"].CreatedBy != "someone" || got["sil_web"].Broad || hidden != "" {
		t.Errorf("root list = %+v, hidden %q, want all with the broad one marked", got, hidden)
	}

	end := func(c *http.Cookie, id string) int {
		return apiDo(t, f.rt, c, http.MethodDelete, "/api/v1/alert-silences/"+id, "").Code
	}
	if a, b := end(f.scoped, "sil_api"), end(f.scoped, "sil_all"); a != http.StatusNotFound || b != http.StatusNotFound {
		t.Errorf("scoped end of unseen silences = %d, %d, want 404", a, b)
	}
	if code := f.byToken(http.MethodDelete, "/api/v1/alert-silences/sil_all", "").Code; code != http.StatusNotFound {
		t.Errorf("token end of an unseen broad silence = %d, want 404", code)
	}
	if got, _ := list(f.member); got["sil_api"].ID == "" || got["sil_api"].CanChange {
		t.Errorf("member list = %+v, want the one for api without change", got)
	}
	if code := end(f.member, "sil_api"); code != http.StatusForbidden {
		t.Errorf("member end of a silence they can read = %d, want 403", code)
	}
	if active := f.active(t); len(active) != 3 {
		t.Fatalf("active silences = %d, want all 3 left", len(active))
	}
	if a, b := end(f.scoped, "sil_web"), end(f.root, "sil_all"); a != http.StatusOK || b != http.StatusOK {
		t.Errorf("allowed ends = %d, %d, want 200", a, b)
	}
}

func TestMuteAccess_MaintenanceWindows(t *testing.T) {
	f := newMuteFixture(t)
	body := func(scope string, targets ...string) string {
		raw, _ := json.Marshal(targets)
		return fmt.Sprintf(`{"name":"nightly","cron":"0 3 * * *","duration":"1h","scope":%q,"targets":%s,"enabled":true}`, scope, raw)
	}
	const path = "/api/v1/alert-maintenance-windows"
	create := func(c *http.Cookie, b string) (string, int) {
		rec := apiDo(t, f.rt, c, http.MethodPost, path, b)
		var res maintenanceWindowResource
		_ = json.Unmarshal(rec.Body.Bytes(), &res)
		return res.ID, rec.Code
	}
	for name, b := range map[string]string{"all": body("all"), "node": body("node", "edge-1"), "app without write": body("app", "web", "API")} {
		if _, code := create(f.scoped, b); code != http.StatusForbidden {
			t.Errorf("scoped create %s = %d, want 403", name, code)
		}
	}
	all, code := create(f.root, body("all"))
	if code != http.StatusCreated {
		t.Fatalf("root create = %d", code)
	}
	own, code := create(f.scoped, body("app", "web"))
	if code != http.StatusCreated {
		t.Fatalf("scoped create for web = %d", code)
	}
	if code := f.byToken(http.MethodPut, path+"/"+all, body("app", "web")).Code; code != http.StatusNotFound {
		t.Errorf("narrowing an unseen wide window = %d, want 404", code)
	}
	readable, code := create(f.root, body("app", "api"))
	if code != http.StatusCreated {
		t.Fatalf("root create for api = %d", code)
	}
	if code := apiDo(t, f.rt, f.member, http.MethodPut, path+"/"+readable, body("app", "web")).Code; code != http.StatusForbidden {
		t.Errorf("member change of a window they can read = %d, want 403", code)
	}
	if code := apiDo(t, f.rt, f.member, http.MethodDelete, path+"/"+readable, "").Code; code != http.StatusForbidden {
		t.Errorf("member delete of a window they can read = %d, want 403", code)
	}
	if code := apiDo(t, f.rt, f.scoped, http.MethodPut, path+"/"+own, body("app", "api")).Code; code != http.StatusForbidden {
		t.Errorf("moving an own window to another app = %d, want 403", code)
	}
	if code := f.byToken(http.MethodDelete, path+"/"+all, "").Code; code != http.StatusNotFound {
		t.Errorf("token delete of an unseen wide window = %d, want 404", code)
	}
	if code := apiDo(t, f.rt, f.scoped, http.MethodDelete, path+"/"+own, "").Code; code != http.StatusNoContent {
		t.Errorf("delete of an own window = %d, want 204", code)
	}
}

func TestMuteAccess_DefaultAlertsNeedRoot(t *testing.T) {
	f := newMuteFixture(t)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, "/api/v1/alert-defaults/any", `{"enabled":false}`},
		{http.MethodPut, "/api/v1/alert-defaults/settings", `{"enabled":false}`},
		{http.MethodPut, "/api/v1/alert-defaults/cert-expiry/email", `{"enabled":false}`},
		{http.MethodPost, "/api/v1/alert-defaults/reset", ``},
	} {
		if rec := apiDo(t, f.rt, f.member, c.method, c.path, c.body); rec.Code != http.StatusForbidden {
			t.Errorf("member %s %s = %d, want 403", c.method, c.path, rec.Code)
		}
	}
	if rec := apiDo(t, f.rt, f.root, http.MethodPost, "/api/v1/alert-defaults/reset", ""); rec.Code != http.StatusOK {
		t.Errorf("root reset = %d %s, want 200", rec.Code, rec.Body)
	}
}

func TestMuteAccess_MaintenanceStillQuietsItsAlerts(t *testing.T) {
	f := newMuteFixture(t)
	f.createForApp(t, "web", true)
	if len(f.active(t)) == 0 {
		t.Fatal("planned maintenance made no silence")
	}
	rec := apiDo(t, f.rt, f.member, http.MethodPost, "/api/v1/scheduled-maintenance", maintenanceBody("app", "web", true))
	if rec.Code != http.StatusCreated {
		t.Errorf("maintenance by a member who may change web = %d %s, want 201", rec.Code, rec.Body)
	}
	f.silence(t, "sil_domain", alerting.SilenceMatcher{Apps: []string{"web"}}, maintenance.SilenceCreatorPrefix+"web.example.com")
	if rec := apiDo(t, f.rt, f.root, http.MethodDelete, "/api/v1/alert-silences/sil_domain", ""); rec.Code != http.StatusConflict {
		t.Errorf("ending a domain maintenance silence = %d, want 409", rec.Code)
	}
}

func TestMuteAccess_Preview(t *testing.T) {
	f := newMuteFixture(t)
	preview := func(c *http.Cookie, query string) mutePreviewResource {
		t.Helper()
		rec := apiDo(t, f.rt, c, http.MethodGet, "/api/v1/alert-silences/preview?"+query, "")
		var res mutePreviewResource
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("preview %s = %d %s", query, rec.Code, rec.Body)
		}
		return res
	}
	if got := preview(f.scoped, "app=web"); !got.Allowed || got.NeedsRoot || got.Rules != 1 {
		t.Errorf("own app = %+v, want 1 rule allowed", got)
	}
	if got := preview(f.scoped, "kind=threshold"); got.Allowed || !got.NeedsRoot || got.Rules != 1 {
		t.Errorf("kind = %+v, want root needed and only the readable rule counted", got)
	}
	if got := preview(f.root, "kind=threshold"); !got.Allowed || got.Rules != 2 {
		t.Errorf("kind as root = %+v, want 2 rules", got)
	}
	if len(f.active(t)) != 0 {
		t.Error("a preview saved a silence")
	}
}

func TestMuteAccess_EndAfterAnAppIsGone(t *testing.T) {
	f := newMuteFixture(t)
	f.saveRule(t, alerting.Rule{ID: "rule-old", Name: "old", Kind: alerting.KindCrashloop, ResourceID: "service:deleted", Enabled: true})
	f.silence(t, "sil_left", alerting.SilenceMatcher{Apps: []string{"web", "deleted"}}, "someone")
	f.silence(t, "sil_rules", alerting.SilenceMatcher{RuleIDs: []string{"rule-web", "rule-old", "removed-rule"}}, "someone")
	f.silence(t, "sil_other", alerting.SilenceMatcher{Apps: []string{"api", "deleted"}}, "someone")
	f.silence(t, "sil_wide", alerting.SilenceMatcher{RuleIDs: []string{"rule-web", "rule-offline"}}, "someone")
	f.silence(t, "sil_gone", alerting.SilenceMatcher{Apps: []string{"deleted"}}, "someone")
	for id, want := range map[string]bool{"sil_left": true, "sil_rules": true, "sil_other": false, "sil_wide": false, "sil_gone": false} {
		if code := apiDo(t, f.rt, f.scoped, http.MethodDelete, "/api/v1/alert-silences/"+id, "").Code; (code == http.StatusOK) != want {
			t.Errorf("end %s = %d, want allowed %t", id, code, want)
		}
	}
	if rec := apiDo(t, f.rt, f.scoped, http.MethodPost, "/api/v1/alert-silences", `{"matchers":{"apps":["web","deleted"]},"duration":"1h"}`); rec.Code != http.StatusForbidden {
		t.Errorf("new mute with an unknown name = %d, want 403", rec.Code)
	}
}

func TestMuteAccess_ListsMarkOnlyWhatIsMuted(t *testing.T) {
	f := newMuteFixture(t)
	f.saveRule(t, alerting.Rule{ID: "rule-deploys", Name: "deploys", Kind: alerting.KindDeployFailed, ResourceID: "service:web", Enabled: true})
	f.silence(t, "sil_web", alerting.SilenceMatcher{Apps: []string{"web"}}, "someone")
	rec := apiDo(t, f.rt, f.root, http.MethodGet, "/api/v1/apps/web/alerts", "")
	var rules []ruleResource
	if err := json.Unmarshal(rec.Body.Bytes(), &rules); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("rules = %d %s (%v)", rec.Code, rec.Body, err)
	}
	muted := map[string]bool{}
	for _, r := range rules {
		muted[r.ID] = r.Silenced
	}
	if !muted["rule-web"] || muted["rule-deploys"] || muted["rule-offline"] {
		t.Errorf("muted = %v, want only the rule about web", muted)
	}
}

func TestMutesOfADeletedApp(t *testing.T) {
	for name, end := range map[string]func(f muteFixture) error{
		"hard delete": func(f muteFixture) error {
			_, err := f.rt.deleteApp(context.Background(), "web")
			return err
		},
		"undo window over": func(f muteFixture) error {
			_, err := f.rt.SweepRecentlyDeleted(context.Background(), time.Now().AddDate(1, 0, 0))
			return err
		},
		"purge": func(f muteFixture) error {
			if rec := apiDo(t, f.rt, f.root, http.MethodDelete, "/api/v1/recently-deleted/app/web", `{"confirm":"web"}`); rec.Code != http.StatusOK {
				return fmt.Errorf("purge = %d %s", rec.Code, rec.Body)
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newMuteFixture(t)
			f.silence(t, "sil_web", alerting.SilenceMatcher{Apps: []string{"web"}}, "someone")
			f.silence(t, "sil_both", alerting.SilenceMatcher{Apps: []string{"web", "api"}}, "someone")
			f.silence(t, "sil_wide", alerting.SilenceMatcher{Severities: []string{"critical"}}, "someone")
			if name != "hard delete" {
				if rec := apiDo(t, f.rt, f.root, http.MethodDelete, "/api/v1/apps/web", `{"confirm":"web"}`); rec.Code >= 300 {
					t.Fatalf("delete = %d %s", rec.Code, rec.Body)
				}
				if n := len(f.active(t)); n != 3 {
					t.Fatalf("active silences = %d while the delete can be undone, want all 3", n)
				}
			}
			if err := end(f); err != nil {
				t.Fatal(err)
			}
			got := map[string]int{}
			for _, s := range f.active(t) {
				got[s.ID] = len(s.Matchers.Apps)
			}
			if len(got) != 2 || got["sil_both"] != 1 || got["sil_wide"] != 0 {
				t.Errorf("active silences and their apps = %v, want sil_both with one app and sil_wide untouched", got)
			}
		})
	}
}
