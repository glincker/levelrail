package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func requireEnvKeyFor(t *testing.T, db *store.DB, app string, keys ...string) {
	t.Helper()
	rules := make([]store.EnvContractRule, 0, len(keys))
	for _, k := range keys {
		rules = append(rules, store.EnvContractRule{Key: k, Required: true})
	}
	if err := db.ReplaceEnvContract(t.Context(), app, rules); err != nil {
		t.Fatal(err)
	}
}

func contractEvents(t *testing.T, db *store.DB, app string) int {
	t.Helper()
	evs, err := db.ListAppEvents(t.Context(), app, nil, time.Time{}, []string{store.AppEventEnvContract}, 50)
	if err != nil {
		t.Fatal(err)
	}
	return len(evs)
}

func TestEnvContractEntries_BulkRedeploy(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, inspectResolver{})
	requireEnvKey(t, db, "NEED_ME")
	body := `{"action":"redeploy","names":["web"]}`

	setEnvContractMode(rt, db, "block")
	code, resp := bulkCall(t, rt, cookie, body)
	if code != http.StatusMultiStatus || bulkStatuses(resp)["web"] == bulkStatusOK {
		t.Fatalf("block bulk redeploy = %d %+v", code, resp)
	}
	if n := contractEvents(t, db, "web"); n != 0 {
		t.Fatalf("block recorded %d warn events", n)
	}

	setEnvContractMode(rt, db, "warn")
	code, resp = bulkCall(t, rt, cookie, body)
	if code != http.StatusMultiStatus || bulkStatuses(resp)["web"] != bulkStatusOK {
		t.Fatalf("warn bulk redeploy = %d %+v", code, resp)
	}
	if n := contractEvents(t, db, "web"); n != 1 {
		t.Fatalf("warn events = %d, want exactly 1", n)
	}
}

func TestEnvContractEntries_DeploySpec(t *testing.T) {
	builder := &fakeBuilder{tag: "img:sha"}
	rt, db := newTestRouterWithBuilder(t, builder, newFakeFetch("/tmp/checkout", nil))
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "myapp-web", Image: "img:old", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	requireEnvKeyFor(t, db, "myapp-web", "NEED_ME")
	post := func() *httptest.ResponseRecorder {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/myapp/deploy-spec", multiDeployBody()))
	}

	setEnvContractMode(rt, db, "block")
	rec := post()
	if rec.Code != http.StatusConflict {
		t.Fatalf("block deploy-spec = %d %s", rec.Code, rec.Body.String())
	}
	assertBlocked(t, rec.Body, "NEED_ME")
	if builder.multiCalls != 0 {
		t.Fatalf("blocked deploy-spec still built: %d", builder.multiCalls)
	}

	setEnvContractMode(rt, db, "warn")
	rec = post()
	if rec.Code != http.StatusCreated || rec.Header().Get(envContractWarningHeader) != "NEED_ME" {
		t.Fatalf("warn deploy-spec = %d header %q %s", rec.Code, rec.Header().Get(envContractWarningHeader), rec.Body.String())
	}
	if n := contractEvents(t, db, "myapp-web"); n != 1 {
		t.Fatalf("warn events = %d, want exactly 1", n)
	}
}

func TestEnvContractEntries_ComposeDeployAndRedeploy(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	post := func(path, body string) *httptest.ResponseRecorder {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, path, body))
	}
	if rec := post("/api/v1/apps/myapp/compose", webOnlyComposeYAML); rec.Code >= 300 {
		t.Fatalf("seed compose = %d %s", rec.Code, rec.Body.String())
	}
	requireEnvKeyFor(t, db, "myapp-web", "NEED_ME")

	setEnvContractMode(rt, db, "block")
	for _, c := range []struct{ path, body string }{
		{"/api/v1/apps/myapp/compose", webOnlyComposeYAML},
		{"/api/v1/apps/myapp/compose/redeploy", `{}`},
	} {
		rec := post(c.path, c.body)
		if rec.Code != http.StatusConflict {
			t.Fatalf("block %s = %d %s", c.path, rec.Code, rec.Body.String())
		}
		assertBlocked(t, rec.Body, "NEED_ME")
	}

	setEnvContractMode(rt, db, "warn")
	for _, c := range []struct{ path, body string }{
		{"/api/v1/apps/myapp/compose", webOnlyComposeYAML},
		{"/api/v1/apps/myapp/compose/redeploy", `{}`},
	} {
		rec := post(c.path, c.body)
		if rec.Code >= 300 || rec.Header().Get(envContractWarningHeader) != "NEED_ME" {
			t.Fatalf("warn %s = %d header %q %s", c.path, rec.Code, rec.Header().Get(envContractWarningHeader), rec.Body.String())
		}
	}
	if n := contractEvents(t, db, "myapp-web"); n != 2 {
		t.Fatalf("warn events = %d, want 2 (one per request)", n)
	}
}

func TestEnvContractEntries_ApprovalRequestAndExecution(t *testing.T) {
	rt, db := newTestRouter(t)
	requester := loginTestSession(t, rt, db)
	seedProtectedDeployFixture(t, db)
	approver := storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy})
	approverCookie := sessionCookieForTest(t, rt, approver.ID)
	grantApprovalStepUp(t, rt, approverCookie, "web")
	deploy := `{"image":"` + requestPendingApprovalImage + `","confirm":true}`

	requireEnvKey(t, db, "NEED_ME")
	setEnvContractMode(rt, db, "block")
	rec := serve(rt, authedRequest(t, requester, http.MethodPost, "/api/v1/apps/web/deploys", deploy))
	if rec.Code != http.StatusConflict {
		t.Fatalf("block approval request = %d %s", rec.Code, rec.Body.String())
	}

	// Contract satisfied at request time, broken again before the approver acts.
	setEnvContractMode(rt, db, "warn")
	if err := db.ReplaceEnvContract(t.Context(), "web", nil); err != nil {
		t.Fatal(err)
	}
	id := requestPendingApproval(t, rt, requester)
	requireEnvKey(t, db, "NEED_ME")
	setEnvContractMode(rt, db, "block")
	rec = serve(rt, authedRequest(t, approverCookie, http.MethodPost, "/api/v1/deploy-approvals/"+id+"/approve", ""))
	if rec.Code != http.StatusConflict {
		t.Fatalf("block approval execution = %d %s", rec.Code, rec.Body.String())
	}
	if svc, _ := db.GetDesiredService(t.Context(), "web"); svc.Image != "levelrail/web:1" {
		t.Fatalf("blocked approval changed image to %s", svc.Image)
	}

	setEnvContractMode(rt, db, "warn")
	rec = serve(rt, authedRequest(t, approverCookie, http.MethodPost, "/api/v1/deploy-approvals/"+id+"/approve", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("warn approval execution = %d %s", rec.Code, rec.Body.String())
	}
	if n := contractEvents(t, db, "web"); n != 1 {
		t.Fatalf("warn events = %d, want 1", n)
	}
}

func TestEnvContractEntries_ScheduledDeploy(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, inspectResolver{})
	requireEnvKey(t, db, "NEED_ME")
	u := storeUserWithAbilitiesForTest(t, db, "scheduler@example.com", []string{AbilityRead, AbilityDeploy})
	d := store.ScheduledDeploy{ID: "sd1", ServiceName: "web", Kind: store.ScheduledDeployKindImage, Image: "nginx:2",
		CreatedByType: store.PrincipalTypeUser, CreatedBy: u.ID}

	setEnvContractMode(rt, db, "block")
	if _, err := rt.ExecuteScheduledDeploy(context.Background(), d); err == nil {
		t.Fatal("block scheduled deploy ran")
	}
	if svc, _ := db.GetDesiredService(t.Context(), "web"); svc.Image != "nginx:1" {
		t.Fatalf("blocked scheduled deploy changed image to %s", svc.Image)
	}

	setEnvContractMode(rt, db, "warn")
	if _, err := rt.ExecuteScheduledDeploy(context.Background(), d); err != nil {
		t.Fatalf("warn scheduled deploy: %v", err)
	}
	if n := contractEvents(t, db, "web"); n != 1 {
		t.Fatalf("warn events = %d, want 1", n)
	}
}

func TestEnvContractEntries_Promote(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedPromotionFixture(t, db)
	requireEnvKeyFor(t, db, "web-prod", "NEED_ME")
	promote := func() *httptest.ResponseRecorder {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web-staging/promote", `{"to":"env_prod","confirm":true}`))
	}

	setEnvContractMode(rt, db, "block")
	rec := promote()
	if rec.Code != http.StatusConflict {
		t.Fatalf("block promote = %d %s", rec.Code, rec.Body.String())
	}
	assertBlocked(t, rec.Body, "NEED_ME")

	setEnvContractMode(rt, db, "warn")
	rec = promote()
	if rec.Code >= 300 || rec.Header().Get(envContractWarningHeader) != "NEED_ME" {
		t.Fatalf("warn promote = %d header %q %s", rec.Code, rec.Header().Get(envContractWarningHeader), rec.Body.String())
	}
}

func TestEnvContractEntries_CanaryPromote(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2","weight":25}`); rec.Code != http.StatusCreated {
		t.Fatalf("start canary = %d %s", rec.Code, rec.Body)
	}
	requireEnvKey(t, db, "NEED_ME")

	setEnvContractMode(rt, db, "block")
	rec := canaryCall(t, rt.handlePromoteCanary, http.MethodPost, ``)
	if rec.Code != http.StatusConflict {
		t.Fatalf("block canary promote = %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "env_contract_blocked") {
		t.Fatalf("body = %s", rec.Body)
	}

	setEnvContractMode(rt, db, "warn")
	rec = canaryCall(t, rt.handlePromoteCanary, http.MethodPost, ``)
	if rec.Code >= 300 || rec.Header().Get(envContractWarningHeader) != "required-keys-affected" {
		t.Fatalf("warn canary promote = %d header %q %s", rec.Code, rec.Header().Get(envContractWarningHeader), rec.Body)
	}
}

// Recovery paths stay ungated: restoring a known state or recreating containers must never be blocked.
func TestEnvContractEntries_RecoveryPathsStayUngated(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, inspectResolver{})
	for _, img := range []string{"nginx:2", "nginx:3"} {
		if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"`+img+`"}`)); rec.Code != http.StatusAccepted {
			t.Fatalf("seed deploy %s = %d %s", img, rec.Code, rec.Body.String())
		}
	}
	requireEnvKey(t, db, "NEED_ME")
	setEnvContractMode(rt, db, "block")

	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2","rollback":true}`))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("rollback in block mode = %d %s", rec.Code, rec.Body.String())
	}
	rec = serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/restart", ``))
	if rec.Code == http.StatusConflict && strings.Contains(rec.Body.String(), "env_contract_blocked") {
		t.Fatalf("restart blocked by the contract: %s", rec.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
}
