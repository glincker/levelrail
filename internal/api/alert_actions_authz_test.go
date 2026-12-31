package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

var allRuleActions = []string{alerting.ActionRestartApp, alerting.ActionRedeployApp, alerting.ActionRunCleanup}

func actionRuleBody(action string) string {
	return `{"name":"cpu","kind":"threshold","metric":"cpu_percent","comparator":">","threshold":80,"enabled":true,"action":"` + action + `"}`
}

func actionRule(id, action string) alerting.Rule {
	return alerting.Rule{ID: id, Name: id, Kind: alerting.KindThreshold, ResourceID: resourceIDForApp("web"), Metric: "cpu_percent",
		Comparator: alerting.GreaterThan, Threshold: 80, Enabled: true, Action: action}
}

func TestRuleActionFollowsAppPolicy(t *testing.T) {
	t.Parallel()
	rt, db, adb := newTestRouterWithAlerting(t)
	seedApp(t, db, "web")
	bootstrapTestAdmin(t, db)
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	attachTestPolicy(t, db, "no-deploy-web", "Deny", AbilityDeploy, "app:web", store.PrincipalTypeUser, denied.ID)
	allowed := storeUserWithAbilitiesForTest(t, db, "allowed@example.com", []string{AbilityRead, AbilityWrite})
	attachTestPolicy(t, db, "deploy-web", "Allow", AbilityDeploy, "app:web", store.PrincipalTypeUser, allowed.ID)
	deniedCookie, allowedCookie := sessionCookieForTest(t, rt, denied.ID), sessionCookieForTest(t, rt, allowed.ID)

	for _, action := range allRuleActions {
		if rec := apiDo(t, rt, deniedCookie, http.MethodPost, "/api/v1/apps/web/alerts", actionRuleBody(action)); rec.Code != http.StatusForbidden {
			t.Errorf("%s with an explicit deny = %d %s, want 403", action, rec.Code, rec.Body.String())
		}
	}
	if rules, err := adb.ListRulesForResource(t.Context(), "service:web"); err != nil || len(rules) != 0 {
		t.Fatalf("refused rules were saved: %+v, %v", rules, err)
	}
	for action, want := range map[string]int{
		alerting.ActionRestartApp:  http.StatusCreated,
		alerting.ActionRedeployApp: http.StatusCreated,
		// Cleanup touches the whole server, so deploy on one app is not enough.
		alerting.ActionRunCleanup: http.StatusForbidden,
	} {
		if rec := apiDo(t, rt, allowedCookie, http.MethodPost, "/api/v1/apps/web/alerts", actionRuleBody(action)); rec.Code != want {
			t.Errorf("%s with a per app allow = %d %s, want %d", action, rec.Code, rec.Body.String(), want)
		}
	}
}

func TestRuleActionRefusedForTeamViewer(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	adb := newTestAlertingDB(t)
	WithAlertRules(adb)(f.rt)
	WithNotificationChannels(adb)(f.rt)
	// The account holds deploy, only its role on the team is read-only.
	u, err := f.rt.createLocalUserInTeam(t.Context(), "alert-viewer@team-a.test", "", teamMatrixPassword,
		[]string{AbilityRead, AbilityWrite, AbilityDeploy}, teamA, store.TeamRoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	cookie := sessionCookieForTest(t, f.rt, u.ID)
	for _, action := range allRuleActions {
		if rec := apiDo(t, f.rt, cookie, http.MethodPost, "/api/v1/apps/"+appA+"/alerts", actionRuleBody(action)); rec.Code != http.StatusForbidden {
			t.Errorf("viewer %s = %d %s, want 403", action, rec.Code, rec.Body.String())
		}
		// The write gate may answer first, so the action check is also asked directly.
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+appA+"/alerts", "")
		if refusal, err := f.rt.ruleActionRefusal(req, appA, action); err != nil || refusal == "" {
			t.Errorf("viewer %s refusal = %q, %v, want a refusal", action, refusal, err)
		}
	}
}

func TestRuleWithActionEditsNeedDeployAgain(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	put := func(id, body string) *httptest.ResponseRecorder {
		return f.byToken(http.MethodPut, "/api/v1/apps/web/alerts/"+id+"?keep_unset=true", body)
	}
	get := func(id string) alerting.Rule {
		t.Helper()
		r, err := f.adb.GetRule(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return *r
	}
	for _, action := range allRuleActions {
		id := "act-" + action
		f.saveRule(t, actionRule(id, action))
		for name, body := range map[string]string{
			"threshold":  `{"threshold":0}`,
			"comparator": `{"comparator":"<"}`,
			"metric":     `{"metric":"memory_percent"}`,
		} {
			if rec := put(id, body); rec.Code != http.StatusForbidden {
				t.Errorf("%s: %s edit = %d %s, want 403", action, name, rec.Code, rec.Body.String())
			}
		}
		if got := get(id); got.Threshold != 80 || got.Comparator != alerting.GreaterThan || got.Metric != "cpu_percent" {
			t.Errorf("%s: refused edit was saved: %+v", action, got)
		}
		if rec := put(id, `{"name":"renamed"}`); rec.Code != http.StatusOK {
			t.Errorf("%s: rename = %d %s, want 200", action, rec.Code, rec.Body.String())
		}
		if rec := put(id, `{"enabled":false}`); rec.Code != http.StatusOK {
			t.Errorf("%s: switch off = %d %s, want 200", action, rec.Code, rec.Body.String())
		}
		if rec := put(id, `{"enabled":true}`); rec.Code != http.StatusForbidden || get(id).Enabled {
			t.Errorf("%s: switch on = %d %s, want 403 and still off", action, rec.Code, rec.Body.String())
		}
		if rec := put(id, `{"action":""}`); rec.Code != http.StatusOK || get(id).Action != "" {
			t.Errorf("%s: drop the action = %d %s, want 200", action, rec.Code, rec.Body.String())
		}
	}
	if rec := put("rule-web", `{"threshold":90}`); rec.Code != http.StatusOK {
		t.Errorf("edit of a rule with no action = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

func TestAppActionNeedsAppScope(t *testing.T) {
	t.Parallel()
	rt, db, _ := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	stored := actionRule("r", alerting.ActionRestartApp)
	for _, action := range []string{alerting.ActionRestartApp, alerting.ActionRedeployApp} {
		moved := actionRule("r", action)
		moved.ResourceID = "database:pg"
		rec := httptest.NewRecorder()
		req := authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/alerts/r", "")
		if rt.authorizeRuleAction(rec, req, "web", moved, &stored) || rec.Code != http.StatusBadRequest {
			t.Errorf("%s moved to a database = %d %s, want 400", action, rec.Code, rec.Body.String())
		}
	}
}

func TestTuningLimitOnRuleWithActionNeedsDeploy(t *testing.T) {
	t.Parallel()
	f := newTuningFixture(t)
	f.saveRule(t, actionRule("rule-web", alerting.ActionRestartApp))
	rec := f.byToken(http.MethodPost, "/api/v1/alert-history/tuning/apply",
		`{"dry_run":false,"items":[{"rule_id":"rule-web","action":"set_limit","old":{"threshold":80},"new":{"threshold":90,"for_duration":"5m"}}]}`)
	var res applyTuningResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || len(res.Results) != 1 {
		t.Fatalf("apply = %d %s, %v", rec.Code, rec.Body.String(), err)
	}
	if res.Results[0].Status != tuneRefused || res.Applied != 0 {
		t.Errorf("result = %+v, want refused", res.Results[0])
	}
	if got, err := f.adb.GetRule(t.Context(), "rule-web"); err != nil || got.Threshold != 80 {
		t.Errorf("rule = %+v, %v, want the limit unchanged", got, err)
	}
}

func TestCopyRuleWithActionNeedsDeployOnTarget(t *testing.T) {
	t.Parallel()
	rt, db, adb := newTestRouterWithAlerting(t)
	bootstrapTestAdmin(t, db)
	seedApp(t, db, "web")
	seedApp(t, db, "api")
	if err := adb.SaveRule(t.Context(), actionRule("act", alerting.ActionRestartApp)); err != nil {
		t.Fatal(err)
	}
	u := storeUserWithAbilitiesForTest(t, db, "copier@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	attachTestPolicy(t, db, "no-deploy-api", "Deny", AbilityDeploy, "app:api", store.PrincipalTypeUser, u.ID)
	rec := apiDo(t, rt, sessionCookieForTest(t, rt, u.ID), http.MethodPost, "/api/v1/apps/web/alerts/copy", `{"targets":["api"]}`)
	var res copyAlertRulesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || len(res.Results) != 1 {
		t.Fatalf("copy = %d %s, %v", rec.Code, rec.Body.String(), err)
	}
	skipped := slices.ContainsFunc(res.Results[0].Skipped, func(s copyAlertRuleSkip) bool { return s.Name == "act" })
	if len(res.Results[0].Added) != 0 || !skipped {
		t.Errorf("result = %+v, want the rule skipped", res.Results[0])
	}
	if rules, err := adb.ListRulesForResource(t.Context(), "service:api"); err != nil || len(rules) != 0 {
		t.Errorf("rules on the target = %+v, %v, want none", rules, err)
	}
}

func TestLastRuleActionReadsTheAuditTrail(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)
	ctx := context.Background()
	if at, err := rt.LastRuleAction(ctx, "r1"); err != nil || !at.IsZero() {
		t.Fatalf("last action of an unused rule = %v, %v, want zero", at, err)
	}
	rt.auditRuleAction(ctx, alerting.ActionRestartApp, "service:web", "r1", "restarted", nil)
	if at, err := rt.LastRuleAction(ctx, "r1"); err != nil || time.Since(at) > time.Minute {
		t.Errorf("last action = %v, %v, want just now", at, err)
	}
	if at, err := rt.LastRuleAction(ctx, "r2"); err != nil || !at.IsZero() {
		t.Errorf("last action of another rule = %v, %v, want zero", at, err)
	}
}
