package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func protectDo(t *testing.T, rt *Router, token, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func saveProtectTarget(t *testing.T, db *store.DB, id, endpoint string) {
	t.Helper()
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: id, Name: id, Provider: store.BackupProviderCustom, Endpoint: endpoint, Region: "r", Bucket: "b", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatalf("SaveBackupTarget() error = %v", err)
	}
}

func itemStatuses(items []templateProtectItem) map[string]int {
	out := map[string]int{}
	for _, it := range items {
		out[it.Kind+":"+it.Status]++
	}
	return out
}

func TestTemplateProtectOutcome_PendingApproval(t *testing.T) {
	for body, want := range map[string]string{
		`{"pending_approval":{"id":"da_1"}}`: "da_1",
		`{"approval_id":"ap_2"}`:             "ap_2",
		`{"status":"held"}`:                  "",
	} {
		status, reason, id := protectOutcome(http.StatusAccepted, []byte(body))
		if status != protectStatusPendingApproval || reason == "" || id != want {
			t.Errorf("protectOutcome(%s) = %q, %q, %q", body, status, reason, id)
		}
	}
}

func TestTemplateInstallProtect_PlanThenApply(t *testing.T) {
	rt, db := newTestRouterWithComposeSecrets(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	const path = "/api/v1/service-templates/wikijs/install"

	var plan templateInstallPlanResponse
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, path+"/plan", `{"name":"wiki"}`, http.StatusOK), &plan)
	if plan.Protection.Target != nil || plan.Protection.TargetGap == "" || len(plan.Protection.Items) == 0 {
		t.Fatalf("plan without target = %+v", plan.Protection)
	}
	if _, err := db.GetDesiredService(ctx, "wiki-wiki"); err == nil {
		t.Fatal("plan installed the app")
	}

	saveProtectTarget(t, db, "bt_local", store.LocalEndpointScheme)
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, path+"/plan", `{"name":"wiki"}`, http.StatusOK), &plan)
	if plan.Protection.Target == nil || plan.Protection.Target.Location != protectLocationControlPlane || plan.Protection.Target.Warning == "" {
		t.Fatalf("local target = %+v", plan.Protection.Target)
	}
	planned := itemStatuses(plan.Protection.Items)
	if planned["volume:planned"] == 0 || planned["compose_database:planned"] != 1 {
		t.Fatalf("planned items = %v", planned)
	}

	composeDo(t, rt, cookie, http.MethodPost, path, `{"name":"wiki","protect":{"schedule":"nope"}}`, http.StatusBadRequest)

	var resp templateInstallResponse
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, path, `{"name":"wiki","protect":{}}`, http.StatusOK), &resp)
	if resp.AppID != "wiki" || resp.Protection == nil {
		t.Fatalf("install = %+v", resp)
	}
	got := itemStatuses(resp.Protection.Items)
	if got["volume:created"] != planned["volume:planned"] || got["compose_database:created"] != 1 || len(resp.Protection.Items) != len(plan.Protection.Items) {
		t.Fatalf("applied items = %+v", resp.Protection.Items)
	}
	cfg, err := db.GetComposeServiceBackup(ctx, "wiki", "db")
	if err != nil || cfg.BackupTargetID != "bt_local" || cfg.BackupRetain <= 0 {
		t.Fatalf("compose db schedule = %+v, %v", cfg, err)
	}
}

func TestTemplateInstallProtect_AuthzNoEscalation(t *testing.T) {
	rt, db := newTestRouterWithComposeSecrets(t)
	loginTestSession(t, rt, db)
	saveProtectTarget(t, db, "bt_remote", "https://s3.example.test")
	const token = "protect-deploy-only"
	seedBoundTestToken(t, db, "tok_protect", token, AbilityRead, AbilityDeploy)
	const path = "/api/v1/service-templates/wikijs/install"

	rec := protectDo(t, rt, token, http.MethodPost, path+"/plan", `{"name":"wiki","protect":{"target_id":"bt_remote"}}`)
	var plan templateInstallPlanResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &plan)
	if rec.Code != http.StatusOK || itemStatuses(plan.Protection.Items)["compose_database:denied"] != 1 {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body)
	}

	rec = protectDo(t, rt, token, http.MethodPost, path, `{"name":"wiki","protect":{"target_id":"bt_remote"}}`)
	var resp templateInstallResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if rec.Code != http.StatusOK || resp.AppID != "wiki" || resp.Protection == nil {
		t.Fatalf("install = %d %s", rec.Code, rec.Body)
	}
	for _, it := range resp.Protection.Items {
		if it.Status != protectStatusDenied {
			t.Errorf("item = %+v, want denied", it)
		}
	}
	if _, err := db.GetComposeServiceBackup(context.Background(), "wiki", "db"); err == nil {
		t.Error("deploy-only token created a database schedule")
	}
	for _, svc := range resp.Services {
		for _, v := range svc.Volumes {
			cfg, err := db.GetServiceVolumeBackupSchedule(context.Background(), svc.Name, v.Name)
			if err == nil && cfg.BackupSchedule != "" {
				t.Errorf("deploy-only token scheduled %s/%s", svc.Name, v.Name)
			}
		}
	}
}

func TestTemplateInstallProtect_AgentModeLimit(t *testing.T) {
	rt, db := newTestRouterWithComposeSecrets(t)
	loginTestSession(t, rt, db)
	saveProtectTarget(t, db, "bt_remote", "https://s3.example.test")
	if err := db.UpdateAIControlSettings(context.Background(), "operate", []string{"custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	token := mintAgent(t, rt, "installer", []string{AbilityRead, AbilityDeploy, AbilityWriteSensitive}, agentIdentity{Name: "install-bot"})
	const path = "/api/v1/service-templates/wikijs/install"
	for _, p := range []string{path + "/plan", path} {
		rec := protectDo(t, rt, token, http.MethodPost, p, `{"name":"wiki","protect":{}}`)
		var out templateInstallResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != http.StatusOK || out.Protection == nil {
			t.Fatalf("%s = %d %s", p, rec.Code, rec.Body)
		}
		for _, it := range out.Protection.Items {
			if it.Status != protectStatusDenied {
				t.Errorf("%s item = %+v, want denied", p, it)
			}
		}
	}
	if _, err := db.GetComposeServiceBackup(context.Background(), "wiki", "db"); err == nil {
		t.Error("agent created a database schedule its mode forbids")
	}
}
