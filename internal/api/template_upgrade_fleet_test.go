package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/templateupgrade"
)

func fleetSetup(t *testing.T, appNames ...string) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	t.Setenv("APP_TEMPLATE_UPGRADE_BACKUP_REQUIRED", "false")
	t.Setenv("APP_TEMPLATE_UPGRADE_WATCH_TIMEOUT", "100ms")
	t.Setenv("APP_TEMPLATE_UPGRADE_WATCH_INTERVAL", "10ms")
	addCapTemplate(t, "", "")
	rt, db := newTestRouterWithComposeSecrets(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	rt.deploySafety = db
	cookie := loginTestSession(t, rt, db)
	for _, n := range appNames {
		composeDo(t, rt, cookie, http.MethodPost, "/api/v1/service-templates/captpl/install", `{"name":"`+n+`","domains":{"web":"`+n+`.example.com"}}`, http.StatusOK)
	}
	return rt, db, cookie
}

func bulkDo(t *testing.T, rt *Router, cookie *http.Cookie, body string) templateUpgradeBulkResponse {
	t.Helper()
	raw := composeDo(t, rt, cookie, http.MethodPost, "/api/v1/template-upgrades/bulk", body, http.StatusOK)
	var resp templateUpgradeBulkResponse
	_ = json.Unmarshal(raw, &resp)
	return resp
}

func waitUpgradeRun(t *testing.T, rt *Router, app string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if run, ok := rt.templateUpgrades.get(app); ok && run.State != upgradeStateWatching {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("upgrade of %s never finished", app)
}

func TestTemplateUpgradeFleet_ListsOnlyUpgradableAndSkipsHighRisk(t *testing.T) {
	rt, _, cookie := fleetSetup(t, "fleeta")
	var list struct {
		Apps []templateUpgradeFleetItem `json:"apps"`
	}
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/template-upgrades", "", http.StatusOK), &list)
	if len(list.Apps) != 0 {
		t.Fatalf("an up to date app listed: %+v", list.Apps)
	}
	replaceCapTemplate(t, "", "", "nginx:1.27.1")
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/template-upgrades", "", http.StatusOK), &list)
	if len(list.Apps) != 1 || list.Apps[0].AppID != "fleeta" || !list.Apps[0].BulkEligible || list.Apps[0].Risk != templateupgrade.RiskLow {
		t.Fatalf("fleet = %+v, want fleeta low risk and bulk eligible", list.Apps)
	}
	replaceCapTemplate(t, "", "", "nginx:2.0.0")
	resp := bulkDo(t, rt, cookie, `{}`)
	if len(resp.Results) != 1 || resp.Results[0].Status != bulkStatusSkip || resp.ConfirmToken == "" {
		t.Fatalf("high risk app must be skipped: %+v", resp)
	}
}

func TestTemplateUpgradeBulk_DryRunDefaultTokenAndApply(t *testing.T) {
	rt, db, cookie := fleetSetup(t, "bulka")
	replaceCapTemplate(t, "", "", "nginx:1.27.1")
	before, _ := db.ListComposeRevisions(context.Background(), "bulka", 10)

	dry := bulkDo(t, rt, cookie, `{}`)
	if !dry.DryRun || dry.ConfirmToken == "" || len(dry.Results) != 1 || dry.Results[0].Status != bulkStatusPlan {
		t.Fatalf("dry run = %+v", dry)
	}
	if after, _ := db.ListComposeRevisions(context.Background(), "bulka", 10); len(after) != len(before) {
		t.Fatal("a dry run changed the app")
	}
	for _, body := range []string{`{"dry_run":false}`, `{"dry_run":false,"confirm_token":"wrong"}`} {
		raw := composeDo(t, rt, cookie, http.MethodPost, "/api/v1/template-upgrades/bulk", body, http.StatusConflict)
		if !strings.Contains(string(raw), errCodeBulkConfirmRequired) {
			t.Fatalf("body %s: %s, want %s", body, raw, errCodeBulkConfirmRequired)
		}
	}
	applied := bulkDo(t, rt, cookie, `{"dry_run":false,"confirm_token":"`+dry.ConfirmToken+`"}`)
	if len(applied.Results) != 1 || applied.Results[0].Status != bulkStatusStart {
		t.Fatalf("apply = %+v", applied)
	}
	waitUpgradeRun(t, rt, "bulka")
	rows, err := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{Action: auditActionTemplateUpgradeBulk})
	if err != nil || len(rows) != 1 || !strings.Contains(rows[0].Detail, `"app":"bulka"`) {
		t.Fatalf("audit rows = %+v, %v; want one for bulka", rows, err)
	}
}

func TestTemplateUpgradeBulk_EmergencyLockFreezeAndCap(t *testing.T) {
	rt, db, cookie := fleetSetup(t, "gatea", "gateb")
	replaceCapTemplate(t, "", "", "nginx:1.27.1")
	ctx := context.Background()
	dry := bulkDo(t, rt, cookie, `{}`)

	// A freeze on one app refuses that app only, and the other still starts.
	if _, err := db.ReplaceDeployFreezeWindows(ctx, store.DeployFreezeScopeApp("gatea"), []store.DeployFreezeWindow{{Cron: "* * * * *", Duration: 2 * time.Hour}}); err != nil {
		t.Fatal(err)
	}
	frozen := bulkDo(t, rt, cookie, `{}`)
	got := map[string]string{}
	for _, r := range frozen.Results {
		got[r.AppID] = r.Status
	}
	if got["gatea"] != bulkStatusRefuse || got["gateb"] != bulkStatusPlan {
		t.Fatalf("dry run under a freeze = %v", got)
	}
	applied := bulkDo(t, rt, cookie, `{"dry_run":false,"confirm_token":"`+dry.ConfirmToken+`"}`)
	got = map[string]string{}
	for _, r := range applied.Results {
		got[r.AppID] = r.Status
	}
	if got["gatea"] != bulkStatusRefuse || got["gateb"] != bulkStatusStart {
		t.Fatalf("apply under a freeze = %v", got)
	}
	waitUpgradeRun(t, rt, "gateb")
	if _, ok := rt.templateUpgrades.get("gatea"); ok {
		t.Fatal("a frozen app was upgraded")
	}

	// The emergency lock refuses the whole apply, with a valid token.
	if err := db.SetEmergencyLock(ctx, "test", "drill", time.Now()); err != nil {
		t.Fatal(err)
	}
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/template-upgrades/bulk", `{"dry_run":false,"confirm_token":"`+dry.ConfirmToken+`"}`, http.StatusLocked)
	// The per-app route is gated too.
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/gatea/template-upgrade", `{}`, http.StatusLocked)

	// Cap: two eligible apps above a limit of one refuse the request before anything runs.
	if _, err := db.ClearEmergencyLock(ctx, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyTemplateBulkUpgradeMaxApps, json.RawMessage(`1`), "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReplaceDeployFreezeWindows(ctx, store.DeployFreezeScopeApp("gatea"), nil); err != nil {
		t.Fatal(err)
	}
	raw := composeDo(t, rt, cookie, http.MethodPost, "/api/v1/template-upgrades/bulk", `{}`, http.StatusBadRequest)
	if !strings.Contains(string(raw), errCodeBulkTooManyApps) {
		t.Fatalf("cap refusal = %s", raw)
	}
}

func TestTemplateUpgradeBulk_ReadOnlyTokenDenied(t *testing.T) {
	rt, db, _ := fleetSetup(t, "denya")
	replaceCapTemplate(t, "", "", "nginx:1.27.1")
	const plaintext = "read-only-fleet-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok_fleet_ro", Name: "fleetro", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRead}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+plaintext)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	if code := do(http.MethodPost, "/api/v1/template-upgrades/bulk", `{"dry_run":false,"confirm_token":"x"}`); code != http.StatusForbidden {
		t.Fatalf("read-only token bulk = %d, want 403", code)
	}
	if code := do(http.MethodGet, "/api/v1/template-upgrades", ""); code != http.StatusOK {
		t.Fatalf("read-only token list = %d, want 200", code)
	}
	if code := do(http.MethodGet, "/api/v1/template-upgrades", ""); code == http.StatusUnauthorized {
		t.Fatal("token not accepted")
	}
}

func TestBulkConfirmTokenStableAndSensitive(t *testing.T) {
	a := []templateUpgradeFleetItem{{AppID: "a", FromVersion: "x=1", ToVersion: "x=2"}, {AppID: "b", FromVersion: "x=1", ToVersion: "x=2"}}
	b := []templateUpgradeFleetItem{a[1], a[0]}
	if bulkConfirmToken(a) != bulkConfirmToken(b) {
		t.Fatal("token depends on order")
	}
	c := []templateUpgradeFleetItem{a[0], {AppID: "b", FromVersion: "x=1", ToVersion: "x=3"}}
	if bulkConfirmToken(a) == bulkConfirmToken(c) {
		t.Fatal("token ignores the target version")
	}
}

func TestTemplateUpgradeRunsSurviveARestart(t *testing.T) {
	rt, db, cookie := fleetSetup(t, "keepa")
	ctx := context.Background()
	if _, err := db.StartTemplateUpgradeRun(ctx, store.TemplateUpgradeRun{AppID: "keepa", State: upgradeStateWatching, FromRevision: 1, StartedAt: "2026-01-01T00:00:00Z"}, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := db.InterruptTemplateUpgradeRuns(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	var run templateUpgradeRun
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/keepa/template-upgrade/run", "", http.StatusOK), &run)
	if run.State != upgradeStateInterrupted {
		t.Fatalf("run = %+v, want interrupted", run)
	}
	replaceCapTemplate(t, "", "", "nginx:1.27.1")
	dry := bulkDo(t, rt, cookie, `{}`)
	bulkDo(t, rt, cookie, `{"dry_run":false,"confirm_token":"`+dry.ConfirmToken+`"}`)
	waitUpgradeRun(t, rt, "keepa")
	want, _ := rt.templateUpgrades.get("keepa")
	var list struct {
		RecentRuns []templateUpgradeRun `json:"recent_runs"`
	}
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/template-upgrades", "", http.StatusOK), &list)
	if len(list.RecentRuns) != 1 || list.RecentRuns[0].State != want.State || list.RecentRuns[0].FinishedAt == "" {
		t.Fatalf("recent runs = %+v, want the finished %q run", list.RecentRuns, want.State)
	}
}

// A new app of a deleted app's name must not show the old upgrade runs.
func TestAppDeleteDropsTemplateUpgradeRuns(t *testing.T) {
	rt, db, cookie := fleetSetup(t, "gonea")
	ctx := context.Background()
	if _, err := db.StartTemplateUpgradeRun(ctx, store.TemplateUpgradeRun{AppID: "gonea", State: upgradeStateSucceeded, StartedAt: time.Now().UTC().Format(time.RFC3339)}, 5); err != nil {
		t.Fatal(err)
	}
	services, err := db.ListServicesByApp(ctx, "gonea")
	if err != nil || len(services) == 0 {
		t.Fatalf("services = %v, %v", services, err)
	}
	for _, s := range services {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/"+s.Name, ""))
		if rec.Code >= 300 {
			t.Fatalf("delete %s = %d %s", s.Name, rec.Code, rec.Body.String())
		}
	}
	composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/gonea/template-upgrade/run", "", http.StatusNotFound)
	if runs, err := db.LatestTemplateUpgradeRuns(ctx); err != nil || len(runs) != 0 {
		t.Errorf("runs after delete = %v, %v", runs, err)
	}
}
