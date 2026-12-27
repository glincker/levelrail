package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const settingsCopyAllSections = `["rollout","auto_rollback","slo_rollback","deploy_safety","cancel_superseded","restart_schedule"]`

func settingsCopyCall(t *testing.T, rt *Router, cookie *http.Cookie, body map[string]any) (int, settingsCopyResponse) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	rt.Handler().ServeHTTP(w, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/settings/copy", string(raw)))
	var resp settingsCopyResponse
	if w.Code == http.StatusMultiStatus {
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v body=%s", err, w.Body.String())
		}
	}
	return w.Code, resp
}

func settingsCopyPut(t *testing.T, rt *Router, cookie *http.Cookie, app, suffix, body string) {
	t.Helper()
	w := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/"+app+"/"+suffix, body))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT %s %s = %d %s", app, suffix, w.Code, w.Body.String())
	}
}

func settingsCopyStatus(resp settingsCopyResponse, app, section string) settingsCopyRow {
	for _, row := range resp.Results {
		if row.App == app && row.Section == section {
			return row
		}
	}
	return settingsCopyRow{}
}

// settingsCopySeed tunes web and leaves api with an older rollout timing that must not survive.
func settingsCopySeed(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db, cookie := newGateRouter(t)
	for _, app := range []string{"web", "api"} {
		if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: app, Image: "nginx:1", Port: 80, Replicas: 3}); err != nil {
			t.Fatal(err)
		}
	}
	settingsCopyPut(t, rt, cookie, "web", "rollout", `{"max_surge":"1","min_available":"2"}`)
	settingsCopyPut(t, rt, cookie, "api", "rollout", `{"max_surge":"2","drain_delay":"9s"}`)
	settingsCopyPut(t, rt, cookie, "web", "auto-rollback", `{"enabled":true}`)
	settingsCopyPut(t, rt, cookie, "web", "auto-rollback-slo-burn", `{"mode":"dry_run"}`)
	settingsCopyPut(t, rt, cookie, "web", "deploy-safety", `{"success_threshold":4}`)
	settingsCopyPut(t, rt, cookie, "web", "cancel-superseded", `{"enabled":true}`)
	settingsCopyPut(t, rt, cookie, "web", "restart-schedule", `{"schedule":"0 4 * * *","timezone":"UTC"}`)
	return rt, db, cookie
}

func TestCopyAppSettings_CopiesOnceAndKeepsInherited(t *testing.T) {
	rt, db, cookie := settingsCopySeed(t)
	ctx := t.Context()
	before, err := db.GetDesiredService(ctx, "api")
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"to": map[string]any{"names": []string{"api", "web"}}, "sections": json.RawMessage(settingsCopyAllSections), "dry_run": true}
	code, plan := settingsCopyCall(t, rt, cookie, body)
	if code != http.StatusMultiStatus || plan.Counts[settingsCopyWould] != 6 || len(plan.Results) != 6 {
		t.Fatalf("plan = %d %+v", code, plan)
	}
	if len(plan.Warnings) != 1 || plan.Warnings[0].Count != 2 {
		t.Errorf("warnings = %+v, want two apps restarting together", plan.Warnings)
	}
	if pol, _, err := db.GetRolloutPolicy(ctx, "api"); err != nil || pol.DrainDelay != "9s" {
		t.Fatalf("dry run changed the rollout: %+v %v", pol, err)
	}

	body["dry_run"] = false
	if code, _ := settingsCopyCall(t, rt, cookie, body); code != http.StatusBadRequest {
		t.Errorf("apply without a preview = %d, want 400", code)
	}
	body["expected"] = plan.Results
	if _, done := settingsCopyCall(t, rt, cookie, body); done.Counts[settingsCopyCopied] != 6 {
		t.Fatalf("apply = %+v", done)
	}
	pol, _, err := db.GetRolloutPolicy(ctx, "api")
	if err != nil || pol.MaxSurge != "1" || pol.MinAvailable != "2" || pol.DrainDelay != "" {
		t.Errorf("rollout = %+v %v, want exactly the source's policy", pol, err)
	}
	safety, err := db.GetDeploySafetySettings(ctx, "api")
	if err != nil || safety.SuccessThreshold == nil || *safety.SuccessThreshold != 4 || safety.WatchWindow != nil {
		t.Errorf("deploy safety = %+v %v, want only the override", safety, err)
	}
	after, err := db.GetDesiredService(ctx, "api")
	if err != nil || after.Image != before.Image || after.RestartNonce != before.RestartNonce {
		t.Errorf("the copy restarted or redeployed the app: %+v %v", after, err)
	}
	if _, again := settingsCopyCall(t, rt, cookie, body); again.Counts[settingsCopySame] != 6 {
		t.Errorf("second run = %+v, want all the same", again.Counts)
	}
	entries, err := db.ListAuditEntries(ctx, 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	copies := 0
	for _, e := range entries {
		if e.Action == settingsCopyAuditAction {
			copies++
		}
	}
	if copies != 1 {
		t.Errorf("copy audit entries = %d, want one for the one changed app", copies)
	}
}

func TestCopyAppSettings_EmptySourceNeedsReset(t *testing.T) {
	rt, db, cookie := newGateRouter(t)
	seedScheduledTaskApp(t, db, "api")
	settingsCopyPut(t, rt, cookie, "api", "rollout", `{"max_surge":"2"}`)
	body := map[string]any{"to": map[string]any{"names": []string{"api"}}, "sections": []string{"rollout"}, "dry_run": true}
	if _, plan := settingsCopyCall(t, rt, cookie, body); settingsCopyStatus(plan, "api", "rollout").Status != settingsCopySourceEmpty {
		t.Fatalf("plan = %+v, want source_empty", plan)
	}
	body["reset_empty"] = true
	_, plan := settingsCopyCall(t, rt, cookie, body)
	body["dry_run"], body["expected"] = false, plan.Results
	if _, done := settingsCopyCall(t, rt, cookie, body); done.Counts[settingsCopyCopied] != 1 {
		t.Fatalf("reset = %+v", done)
	}
	if _, found, err := db.GetRolloutPolicy(t.Context(), "api"); err != nil || found {
		t.Errorf("rollout policy still set: %v %v", found, err)
	}
}

func TestCopyAppSettings_SkipsWhatMustNotChange(t *testing.T) {
	rt, db, _ := settingsCopySeed(t)
	ctx := t.Context()
	for _, app := range []string{"locked", "denied", "hidden", "small", "prod"} {
		seedScheduledTaskApp(t, db, app)
	}
	if err := db.SetAppProtection(ctx, "locked", "demo week", "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "production", Protected: true, CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "prod", "env_prod"); err != nil {
		t.Fatal(err)
	}
	user := storeUserWithAbilitiesForTest(t, db, "copy@example.com", []string{AbilityRead, AbilityDeploy})
	attachTestPolicy(t, db, "deny-deploy", "Deny", AbilityDeploy, "app:denied", store.PrincipalTypeUser, user.ID)
	attachTestPolicy(t, db, "deny-all", "Deny", "*", "app:hidden", store.PrincipalTypeUser, user.ID)
	cookie := sessionCookieForTest(t, rt, user.ID)

	body := map[string]any{"to": map[string]any{"names": []string{"api", "locked", "denied", "hidden", "small", "prod"}}, "sections": []string{"rollout"}, "dry_run": true}
	_, plan := settingsCopyCall(t, rt, cookie, body)
	got := map[string]string{}
	for _, row := range plan.Results {
		got[row.App] = row.Status
	}
	for app, want := range map[string]string{
		"api": settingsCopyWould, "locked": settingsCopyProtected, "prod": settingsCopyProtected,
		"denied": settingsCopyDenied, "hidden": settingsCopyNotFound, "small": settingsCopyInvalid,
	} {
		if got[app] != want {
			t.Errorf("%s = %q, want %q", app, got[app], want)
		}
	}
	// Even a forged preview row must not get past the checks.
	forged := append([]settingsCopyRow{}, plan.Results...)
	for _, app := range []string{"locked", "prod", "denied", "hidden", "small"} {
		forged = append(forged, settingsCopyRow{App: app, Section: "rollout", Status: settingsCopyWould, After: plan.Sections[0].Value})
	}
	body["dry_run"], body["expected"] = false, forged
	if _, done := settingsCopyCall(t, rt, cookie, body); done.Counts[settingsCopyCopied] != 1 {
		t.Errorf("apply = %+v, want only api copied", done.Counts)
	}
	for _, app := range []string{"locked", "prod", "denied", "hidden", "small"} {
		if _, found, err := db.GetRolloutPolicy(ctx, app); err != nil || found {
			t.Errorf("%s was changed: %v %v", app, found, err)
		}
	}
}

// failingCopyStore refuses one app's rollout write, so the rest must still go through.
type failingCopyStore struct {
	*store.DB
}

func (s failingCopyStore) SetRolloutPolicy(ctx context.Context, p store.RolloutPolicy) error {
	if p.ServiceName == "bad" {
		return context.DeadlineExceeded
	}
	return s.DB.SetRolloutPolicy(ctx, p)
}

func TestCopyAppSettings_ChangedSincePlanAndPartialFailure(t *testing.T) {
	rt, db, cookie := settingsCopySeed(t)
	for _, app := range []string{"bad", "moved"} {
		if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: app, Image: "nginx:1", Port: 80, Replicas: 3}); err != nil {
			t.Fatal(err)
		}
	}
	body := map[string]any{"to": map[string]any{"names": []string{"api", "bad", "moved"}}, "sections": []string{"rollout"}, "dry_run": true}
	_, plan := settingsCopyCall(t, rt, cookie, body)
	settingsCopyPut(t, rt, cookie, "moved", "rollout", `{"max_surge":"3"}`)
	rt.apps = failingCopyStore{db}
	body["dry_run"], body["expected"] = false, plan.Results
	_, done := settingsCopyCall(t, rt, cookie, body)
	for app, want := range map[string]string{"api": settingsCopyCopied, "bad": settingsCopyFailed, "moved": settingsCopyChanged} {
		if row := settingsCopyStatus(done, app, "rollout"); row.Status != want {
			t.Errorf("%s = %+v, want %s", app, row, want)
		}
	}
	if pol, _, err := db.GetRolloutPolicy(t.Context(), "moved"); err != nil || pol.MaxSurge != "3" {
		t.Errorf("moved was overwritten: %+v %v", pol, err)
	}
}

func TestSpreadRestartSchedule(t *testing.T) {
	first, ok := spreadRestartSchedule("50 23 * * *", "api", 60)
	second, _ := spreadRestartSchedule("50 23 * * *", "api", 60)
	if !ok || first != second {
		t.Fatalf("spread = %q then %q (%v), want one stable answer", first, second, ok)
	}
	if _, err := parseRestartSchedule(first, time.UTC, time.Now(), time.Hour); err != nil {
		t.Errorf("spread schedule %q is invalid: %v", first, err)
	}
	for _, expr := range []string{"@every 24h", "*/90 4 * * *", "0 4 * *"} {
		if got, ok := spreadRestartSchedule(expr, "api", 60); ok {
			t.Errorf("%q was moved to %q, want a refusal", expr, got)
		}
	}
	if got, ok := spreadRestartSchedule("59 23 * * 1", "api", 60); ok {
		t.Errorf("weekly schedule moved past midnight to %q, want a refusal", got)
	}
}

// otherProjectApp places an app in a dev environment of a project the agent may not write to.
func otherProjectApp(t *testing.T, db *store.DB, name string) {
	t.Helper()
	ctx := t.Context()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_b", Name: "b", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_b", ProjectID: "proj_b", Name: "dev", Kind: "dev", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedScheduledTaskApp(t, db, name)
	if err := db.SetServiceEnvironment(ctx, name, "env_b"); err != nil {
		t.Fatal(err)
	}
}

func settingsCopyAsAgent(t *testing.T, rt *Router, token, body string) settingsCopyResponse {
	t.Helper()
	rec := gateDo(rt, http.MethodPost, "/api/v1/apps/devapp/settings/copy", token, body)
	var resp settingsCopyResponse
	if rec.Code != http.StatusMultiStatus || json.Unmarshal(rec.Body.Bytes(), &resp) != nil {
		t.Fatalf("agent copy = %d %s", rec.Code, rec.Body.String())
	}
	return resp
}

func TestCopyAppSettings_AgentStaysInItsProjects(t *testing.T) {
	rt, db, _, token := heldDeploySetup(t)
	if err := db.SetRolloutPolicy(t.Context(), store.RolloutPolicy{ServiceName: "devapp", MaxSurge: "1"}); err != nil {
		t.Fatal(err)
	}
	otherProjectApp(t, db, "other")
	seedScheduledTaskApp(t, db, "inside")
	if err := db.SetServiceEnvironment(t.Context(), "inside", "env_dev"); err != nil {
		t.Fatal(err)
	}
	setAgentSetting(t, rt, runtimesettings.KeyAgentWriteScope, `"projects"`)
	setAgentSetting(t, rt, runtimesettings.KeyAgentWriteProjects, `["proj_global"]`)

	settingsCopyAsAgent(t, rt, token, `{"to":{"names":["inside","other"]},"sections":["rollout"],"dry_run":true}`)
	done := settingsCopyAsAgent(t, rt, token, `{"to":{"names":["inside","other"]},"sections":["rollout"],"expected":[`+
		`{"app":"inside","section":"rollout","before":"","after":"max_surge=1"},{"app":"other","section":"rollout","before":"","after":"max_surge=1"}]}`)
	if row := settingsCopyStatus(done, "other", ""); row.Status != settingsCopyDenied || row.Message != msgAgentOutOfScope {
		t.Errorf("other = %+v, want denied as out of scope", row)
	}
	if row := settingsCopyStatus(done, "inside", "rollout"); row.Status != settingsCopyCopied {
		t.Errorf("inside = %+v, want copied", row)
	}
	if _, found, err := db.GetRolloutPolicy(t.Context(), "other"); err != nil || found {
		t.Errorf("the app outside the scope was changed: %v %v", found, err)
	}
}

func TestCopyAppSettings_AgentCannotClearWithoutApproval(t *testing.T) {
	for _, c := range []struct{ name, saved, env, want string }{
		{"approval off", "", "", settingsCopyCopied},
		{"approval on", "true", "", settingsCopyDenied},
		{"unreadable", "", "maybe", settingsCopyDenied},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("APP_AGENT_DESTRUCTIVE_APPROVAL", c.env)
			rt, db, admin, token := heldDeploySetup(t)
			seedScheduledTaskApp(t, db, "tuned")
			if err := db.SetServiceEnvironment(t.Context(), "tuned", "env_dev"); err != nil {
				t.Fatal(err)
			}
			settingsCopyPut(t, rt, admin, "tuned", "rollout", `{"max_surge":"2"}`)
			if c.saved != "" {
				setAgentSetting(t, rt, runtimesettings.KeyAgentDestructiveApproval, c.saved)
			}
			body := `{"to":{"names":["tuned"]},"sections":["rollout"],"reset_empty":true,`
			if c.want == settingsCopyDenied {
				plan := settingsCopyAsAgent(t, rt, token, body+`"dry_run":true}`)
				if row := settingsCopyStatus(plan, "tuned", "rollout"); row.Status != settingsCopyDenied {
					t.Errorf("preview = %+v, want denied", row)
				}
			}
			done := settingsCopyAsAgent(t, rt, token, body+`"expected":[{"app":"tuned","section":"rollout","before":"max_surge=2","after":""}]}`)
			if row := settingsCopyStatus(done, "tuned", "rollout"); row.Status != c.want {
				t.Errorf("apply = %+v, want %s", row, c.want)
			}
			if _, found, err := db.GetRolloutPolicy(t.Context(), "tuned"); err != nil || found != (c.want == settingsCopyDenied) {
				t.Errorf("policy kept = %v %v", found, err)
			}
		})
	}
}

func TestApplySettingsCopy_ReadsAgainBeforeWriting(t *testing.T) {
	rt, db, cookie := settingsCopySeed(t)
	sections, err := rt.pickSettingsCopySections([]string{settingsCopyAutoRollback})
	if err != nil {
		t.Fatal(err)
	}
	// Planned while the app was "on"; it is "off" by the time of the write.
	row := settingsCopyRow{App: "api", Section: settingsCopyAutoRollback, Status: settingsCopyWould, Before: "on", After: "on"}
	run := settingsCopyRun{expected: map[[2]string]settingsCopyRow{{"api", settingsCopyAutoRollback}: row}}
	want := settingsCopyValue{set: true, text: "on", body: setAutoRollbackRequest{Enabled: true}}
	r := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/settings/copy", "")
	if got := rt.applySettingsCopy(r, sections[0], want, row, run); got.Status != settingsCopyChanged {
		t.Errorf("row = %+v, want changed", got)
	}
	if svc, err := db.GetDesiredService(t.Context(), "api"); err != nil || svc.AutoRollbackOnCrashloop {
		t.Errorf("a stale plan was written: %v", err)
	}
}

// The source must allow deploy too: its name in the path is no way around a policy on that app.
func TestCopyAppSettings_SourceNeedsDeploy(t *testing.T) {
	rt, db, _ := settingsCopySeed(t)
	body := map[string]any{"to": map[string]any{"names": []string{"api"}}, "sections": []string{"rollout"}, "dry_run": true}
	for _, c := range []struct {
		name, action string
		allowed      bool
	}{{"open", "", true}, {"nodeploy", AbilityDeploy, false}, {"noread", AbilityRead, false}, {"hidden", "*", false}} {
		user := storeUserWithAbilitiesForTest(t, db, c.name+"@example.com", []string{AbilityRead, AbilityDeploy})
		if c.action != "" {
			attachTestPolicy(t, db, "deny-"+c.name, "Deny", c.action, "app:web", store.PrincipalTypeUser, user.ID)
		}
		if code, _ := settingsCopyCall(t, rt, sessionCookieForTest(t, rt, user.ID), body); (code == http.StatusMultiStatus) != c.allowed {
			t.Errorf("%s: copy from web = %d, want allowed %v", c.name, code, c.allowed)
		}
	}
}

func TestCopyAppSettings_HealthCheckIsOptInAndWarnsOnPort(t *testing.T) {
	rt, db, cookie := settingsCopySeed(t)
	ctx := t.Context()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "other", Image: "nginx:1", Port: 3000, Replicas: 1}); err != nil {
		t.Fatal(err)
	}
	settingsCopyPut(t, rt, cookie, "web", "health", `{"readiness":{"path":"/healthz"}}`)
	to := map[string]any{"names": []string{"other"}}

	_, plain := settingsCopyCall(t, rt, cookie, map[string]any{"to": to, "dry_run": true})
	if row := settingsCopyStatus(plain, "other", settingsCopyHealthCheck); row.App != "" {
		t.Errorf("health check copied without being named: %+v", row)
	}

	body := map[string]any{"to": to, "sections": []string{settingsCopyHealthCheck}, "dry_run": true}
	_, plan := settingsCopyCall(t, rt, cookie, body)
	if len(plan.Warnings) != 1 || plan.Warnings[0].Code != settingsCopyWarnPort {
		t.Errorf("warnings = %+v, want the port warning", plan.Warnings)
	}
	body["dry_run"], body["expected"] = false, plan.Results
	_, done := settingsCopyCall(t, rt, cookie, body)
	if got := settingsCopyStatus(done, "other", settingsCopyHealthCheck).Status; got != settingsCopyCopied {
		t.Fatalf("status = %q, want copied", got)
	}
	svc, err := db.GetDesiredService(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Health == nil || svc.Health.Readiness == nil || svc.Health.Readiness.Path != "/healthz" {
		t.Errorf("health = %+v", svc.Health)
	}
}
