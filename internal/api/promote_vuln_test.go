package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// seedScannedPromotion scans web-staging's image with the fake scanner (1 critical, 1 low).
func seedScannedPromotion(t *testing.T, protected bool) (*Router, *http.Cookie) {
	t.Helper()
	rt, db, svc, _ := newSupplyChainTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedPromotionFixture(t, db)
	if err := db.SetEnvironmentProtected(ctx, "env_prod", protected); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_vuln", ServiceName: "web-staging", Image: "levelrail/web:2", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AfterBuild(ctx, "web-staging", "dep_vuln", build.Attestations{SBOM: []byte(testSPDX), Provenance: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := svc.SaveSettings(ctx, "web-staging", supplychain.SettingsPatch{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ScanNow(ctx, "web-staging", "dep_vuln"); err != nil {
		t.Fatal(err)
	}
	return rt, cookie
}

func setPromoteVulnGate(t *testing.T, rt *Router, value string) {
	t.Helper()
	setPromoteVulnSetting(t, rt, runtimesettings.KeyPromoteVulnGate, value)
}

func setPromoteVulnSetting(t *testing.T, rt *Router, key, value string) {
	t.Helper()
	if _, err := rt.runtimeSettings.Set(context.Background(), key, json.RawMessage(`"`+value+`"`), "test"); err != nil {
		t.Fatal(err)
	}
}

// seedScannedBulk is the staging and production pair of the bulk promote tests with web-staging scanned.
func seedScannedBulk(t *testing.T) (*Router, *http.Cookie) {
	t.Helper()
	rt, db, svc, _ := newSupplyChainTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedBulkPromoteFixture(t, db)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_vuln", ServiceName: "web-staging", Image: "levelrail/web:2", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AfterBuild(ctx, "web-staging", "dep_vuln", build.Attestations{SBOM: []byte(testSPDX), Provenance: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := svc.SaveSettings(ctx, "web-staging", supplychain.SettingsPatch{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ScanNow(ctx, "web-staging", "dep_vuln"); err != nil {
		t.Fatal(err)
	}
	return rt, cookie
}

func TestPromoteVulnGate_BulkBlocksUnlessForced(t *testing.T) {
	rt, cookie := seedScannedBulk(t)
	setPromoteVulnGate(t, rt, "critical")

	var preview environmentPromotePreview
	rec := scCall(t, rt, cookie, http.MethodGet, "/api/v1/projects/proj_1/environments/promote-preview?from=env_stg&to=env_prod", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("preview status %d err %v body %s", rec.Code, err, rec.Body.String())
	}
	if len(preview.Apps) != 1 || preview.Apps[0].Vulnerabilities == nil || !preview.Apps[0].Vulnerabilities.Blocked {
		t.Fatalf("preview apps = %+v, want the changed row reported as blocked", preview.Apps)
	}

	var res environmentPromoteResult
	rec = scCall(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_stg","to":"env_prod","confirm":true}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode %v body %s", err, rec.Body.String())
	}
	if res.Pending != 0 || len(res.Apps) != 1 || res.Apps[0].Status != bulkPromoteBlocked || !strings.Contains(res.Apps[0].Reason, "vulnerability gate") {
		t.Fatalf("result = %+v, want the app blocked by the gate and nothing pending", res)
	}

	res = environmentPromoteResult{}
	rec = scCall(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_stg","to":"env_prod","confirm":true,"force":true}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Pending != 1 {
		t.Fatalf("forced result = %+v err %v body %s, want one pending approval", res, err, rec.Body.String())
	}
}

func TestPromoteVulnGate_HoldGoesToApprovers(t *testing.T) {
	rt, cookie := seedScannedBulk(t)
	setPromoteVulnGate(t, rt, "critical")
	setPromoteVulnSetting(t, rt, runtimesettings.KeyPromoteVulnGateAction, "hold")

	var preview environmentPromotePreview
	rec := scCall(t, rt, cookie, http.MethodGet, "/api/v1/projects/proj_1/environments/promote-preview?from=env_stg&to=env_prod", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil || len(preview.Apps) != 1 {
		t.Fatalf("preview err %v body %s", err, rec.Body.String())
	}
	if v := preview.Apps[0].Vulnerabilities; v == nil || !v.Held || v.Blocked {
		t.Fatalf("preview vulnerabilities = %+v, want held and not blocked", v)
	}

	var res environmentPromoteResult
	rec = scCall(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_stg","to":"env_prod","confirm":true}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Pending != 1 {
		t.Fatalf("hold result = %+v err %v body %s, want one pending approval without force", res, err, rec.Body.String())
	}

	var list struct {
		Approvals []deployApprovalResource `json:"approvals"`
	}
	rec = scCall(t, rt, cookie, http.MethodGet, "/api/v1/deploy-approvals?status=pending", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Approvals) != 1 {
		t.Fatalf("approvals err %v body %s", err, rec.Body.String())
	}
	if v := list.Approvals[0].Vulnerabilities; v == nil || !v.Held || v.Counts.Critical != 1 {
		t.Fatalf("approval vulnerabilities = %+v, want the held findings next to the request", v)
	}
}

func TestPromoteVulnGate_HoldSinglePromoteIsNotARefusal(t *testing.T) {
	rt, cookie := seedScannedPromotion(t, true)
	setPromoteVulnGate(t, rt, "high")
	setPromoteVulnSetting(t, rt, runtimesettings.KeyPromoteVulnGateAction, "hold")

	var got promotePreviewResource
	rec := scCall(t, rt, cookie, http.MethodGet, "/api/v1/apps/web-staging/promote/preview?to=env_prod", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Vulnerabilities == nil || !got.Vulnerabilities.Held || len(got.Blockers) != 0 {
		t.Fatalf("preview = %+v blockers %v err %v, want held and no blocker", got.Vulnerabilities, got.Blockers, err)
	}
	if rec := scCall(t, rt, cookie, http.MethodPost, "/api/v1/apps/web-staging/promote", `{"to":"env_prod","confirm":true}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d body %s, want 202 pending approval", rec.Code, rec.Body.String())
	}
}

func TestPromoteVulnGate_PreviewReportsAndBlocks(t *testing.T) {
	rt, cookie := seedScannedPromotion(t, true)

	var got promotePreviewResource
	rec := scCall(t, rt, cookie, http.MethodGet, "/api/v1/apps/web-staging/promote/preview?to=env_prod", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status %d err %v body %s", rec.Code, err, rec.Body.String())
	}
	v := got.Vulnerabilities
	if v == nil || v.Counts.Critical != 1 || v.Counts.Low != 1 || v.Blocked || len(got.Blockers) != 0 {
		t.Fatalf("gate off: vulnerabilities = %+v blockers = %v, want counts reported and no block", v, got.Blockers)
	}

	setPromoteVulnGate(t, rt, "critical")
	rec = scCall(t, rt, cookie, http.MethodGet, "/api/v1/apps/web-staging/promote/preview?to=env_prod", "")
	got = promotePreviewResource{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Vulnerabilities == nil || !got.Vulnerabilities.Blocked || len(got.Blockers) != 1 || !strings.Contains(got.Blockers[0], "vulnerability gate") {
		t.Fatalf("gate critical: vulnerabilities = %+v blockers = %v, want blocked", got.Vulnerabilities, got.Blockers)
	}
}

func TestPromoteVulnGate_PromoteRefusedUnlessForced(t *testing.T) {
	rt, cookie := seedScannedPromotion(t, true)
	setPromoteVulnGate(t, rt, "high")

	rec := scCall(t, rt, cookie, http.MethodPost, "/api/v1/apps/web-staging/promote", `{"to":"env_prod","confirm":true}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "vulnerability gate") {
		t.Fatalf("status %d body %s, want 409 naming the gate", rec.Code, rec.Body.String())
	}
	rec = scCall(t, rt, cookie, http.MethodPost, "/api/v1/apps/web-staging/promote", `{"to":"env_prod","confirm":true,"force":true}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("forced status %d body %s, want 202", rec.Code, rec.Body.String())
	}
}

func TestPromoteVulnGate_UnprotectedTargetAndLowFindingsPass(t *testing.T) {
	rt, cookie := seedScannedPromotion(t, false)
	setPromoteVulnGate(t, rt, "critical")
	if rec := scCall(t, rt, cookie, http.MethodPost, "/api/v1/apps/web-staging/promote", `{"to":"env_prod","confirm":true}`); rec.Code != http.StatusAccepted {
		t.Fatalf("unprotected target status %d body %s, want 202", rec.Code, rec.Body.String())
	}
}

func TestPromoteVulnAtOrAbove(t *testing.T) {
	c := supplychain.Counts{Critical: 1, High: 2, Medium: 3, Low: 4, Unknown: 5}
	for threshold, want := range map[string]int{"off": 1, "critical": 1, "high": 3, "medium": 6, "low": 15} {
		if got := promoteVulnAtOrAbove(c, threshold); got != want {
			t.Errorf("%s = %d, want %d", threshold, got, want)
		}
	}
}
