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

// grantApprovalStepUp issues a manage grant for each app so a test can decide approvals as that session.
func grantApprovalStepUp(t *testing.T, rt *Router, c *http.Cookie, apps ...string) {
	t.Helper()
	uid, ok := rt.currentSessionUserID(authedRequest(t, c, http.MethodGet, "/api/v1/apps", ""))
	if !ok {
		t.Fatal("session cookie has no user")
	}
	for _, app := range apps {
		rt.envProtect.grants.issue(c.Value, uid, stepUpActionManage, app, stepUpMethodPassword, time.Minute, time.Now())
	}
}

func TestDeployApprovalDecisionNeedsStepUp(t *testing.T) {
	rt, db := newTestRouter(t)
	requester := loginTestSession(t, rt, db)
	seedProtectedDeployFixture(t, db)
	approver := storeUserWithAbilitiesForTest(t, db, "stepup-approver@example.com", []string{AbilityRead, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, approver.ID)

	do := func(id, verb string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-approvals/"+id+"/"+verb, ""))
		return rec
	}

	id := requestPendingApproval(t, rt, requester)
	for _, verb := range []string{"approve", "reject"} {
		rec := do(id, verb)
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != errCodeStepUpRequired {
			t.Fatalf("%s without step-up: status = %d, code = %q, want 403 %s", verb, rec.Code, errorCode(t, rec), errCodeStepUpRequired)
		}
	}

	// The grant is scoped to the app, so another app's grant must not unlock it.
	rt.envProtect.grants.issue(cookie.Value, approver.ID, stepUpActionManage, "other", stepUpMethodPassword, time.Minute, time.Now())
	if rec := do(id, "approve"); rec.Code != http.StatusForbidden {
		t.Fatalf("approve with another app's grant: status = %d, want 403", rec.Code)
	}

	rt.envProtect.grants.issue(cookie.Value, approver.ID, stepUpActionManage, "web", stepUpMethodPassword, time.Minute, time.Now())
	if rec := do(id, "approve"); rec.Code != http.StatusOK {
		t.Fatalf("approve with step-up: status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestBatchApprovalNeedsStepUpForEveryApp(t *testing.T) {
	rt, db := newTestRouter(t)
	requester := loginTestSession(t, rt, db)
	seedBulkPromoteFixture(t, db)
	rec := bulkPromoteRequest(t, rt, requester, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_stg","to":"env_prod","confirm":true}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("promote: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	var res environmentPromoteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode promote: %v", err)
	}
	approver := storeUserWithAbilitiesForTest(t, db, "batch-stepup@example.com", []string{AbilityRead, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, approver.ID)
	path := "/api/v1/deploy-approvals/batches/" + res.BatchID + "/approve"

	rec = bulkPromoteRequest(t, rt, cookie, http.MethodPost, path, "")
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != errCodeStepUpRequired {
		t.Fatalf("batch without step-up: status = %d, code = %q, want 403 %s", rec.Code, errorCode(t, rec), errCodeStepUpRequired)
	}
	if svc, _ := db.GetDesiredService(context.Background(), "web-production"); svc.Image != "levelrail/web:1" {
		t.Fatalf("refused batch changed the target: %q", svc.Image)
	}
	rt.envProtect.grants.issue(cookie.Value, approver.ID, stepUpActionManage, "other", stepUpMethodPassword, time.Minute, time.Now())
	rec = bulkPromoteRequest(t, rt, cookie, http.MethodPost, path, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("batch with another app's grant: status = %d, want 403", rec.Code)
	}
}

func TestBatchApprovalStepUpCoversEveryVisibleAppAmongHiddenRows(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	const batch = "batch_mixed"
	for id, app := range map[string]string{"appr_mix_a": appA, "appr_mix_a2": appA2, "appr_mix_b": appB} {
		if err := f.db.SaveDeployApproval(ctx, store.DeployApproval{ID: id, ServiceName: app, Action: "deploy", Image: "nginx:2", BatchID: batch,
			Status: store.DeployApprovalStatusPending, CreatedAt: "2026-10-01T00:00:00Z", ExpiresAt: "2099-01-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	admin := f.cookies[store.TeamRoleAdmin]
	f.rt.envProtect.grants.issue(admin.Value, f.members[store.TeamRoleAdmin].ID, stepUpActionManage, appA, stepUpMethodPassword, time.Minute, time.Now())
	code, body := teamDo(t, f.rt, http.MethodPost, "/api/v1/deploy-approvals/batches/"+batch+"/approve", "", withCookie(admin))
	if code != http.StatusForbidden || !strings.Contains(body, errCodeStepUpRequired) {
		t.Fatalf("partial grant batch: status = %d, body = %s, want 403 %s", code, body, errCodeStepUpRequired)
	}
	for _, id := range []string{"appr_mix_a", "appr_mix_a2", "appr_mix_b"} {
		if a, err := f.db.GetDeployApproval(ctx, id); err != nil || a.Status != store.DeployApprovalStatusPending {
			t.Fatalf("approval %s decided or unreadable: %+v, %v", id, a, err)
		}
	}
}

func TestDeployApprovalTokenStepUpProofIsVerified(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	adminID, _ := rt.currentSessionUserID(authedRequest(t, admin, http.MethodGet, "/api/v1/apps", ""))
	seedProtectedDeployFixture(t, db)
	requester := storeUserWithAbilitiesForTest(t, db, "token-requester@example.com", []string{AbilityRead, AbilityDeploy})
	reqCookie := sessionCookieForTest(t, rt, requester.ID)
	plain := "approval-token-secret"
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok_appr", Name: "appr", TokenHash: hashToken(plain), Abilities: []string{AbilityRead, AbilityDeploy}, OwnerUserID: adminID}); err != nil {
		t.Fatal(err)
	}
	do := func(id, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/deploy-approvals/"+id+"/approve", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+plain)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	id := requestPendingApproval(t, rt, reqCookie)
	if rec := do(id, `{"step_up":{"method":"password","password":"wrong-password"}}`); rec.Code != http.StatusForbidden {
		t.Fatalf("token with a wrong proof: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := do(id, `{"step_up":{"method":"password","password":"`+testAdminPassword+`"}}`); rec.Code != http.StatusOK {
		t.Fatalf("token with the right proof: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	id = requestPendingApproval(t, rt, reqCookie)
	if rec := do(id, ""); rec.Code != http.StatusOK {
		t.Fatalf("token without a proof: status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestBatchApprovalVerifiesProofOncePerRequest(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	adminID, _ := rt.currentSessionUserID(authedRequest(t, admin, http.MethodGet, "/api/v1/apps", ""))
	ctx := context.Background()
	const batch = "batch_once"
	for id, app := range map[string]string{"appr_once_a": "app-a", "appr_once_b": "app-b", "appr_once_c": "app-c"} {
		if err := db.SaveDeployApproval(ctx, store.DeployApproval{ID: id, ServiceName: app, Action: "deploy", Image: "nginx:2", BatchID: batch,
			Status: store.DeployApprovalStatusPending, CreatedAt: "2026-10-01T00:00:00Z", ExpiresAt: "2099-01-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	plain := "batch-once-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_once", Name: "once", TokenHash: hashToken(plain), Abilities: []string{AbilityRead, AbilityDeploy}, OwnerUserID: adminID}); err != nil {
		t.Fatal(err)
	}
	do := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/deploy-approvals/batches/"+batch+"/approve", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+plain)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	count := func(action string) int {
		rows, err := db.ListAuditEntries(ctx, 100, nil, store.AuditEntryFilter{Action: action})
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	if rec := do(`{"step_up":{"method":"password","password":"wrong-password"}}`); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong proof: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if n := count(auditActionStepUpFailed); n != 1 {
		t.Fatalf("failed attempts = %d, want 1", n)
	}
	if a, err := db.GetDeployApproval(ctx, "appr_once_a"); err != nil || a.Status != store.DeployApprovalStatusPending {
		t.Fatalf("wrong proof decided a row: %+v, %v", a, err)
	}
	if rec := do(`{"step_up":{"method":"password","password":"` + testAdminPassword + `"}}`); rec.Code != http.StatusOK {
		t.Fatalf("right proof: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if n := count(auditActionStepUpVerified); n != 1 {
		t.Fatalf("verifications for a 3 app batch = %d, want 1", n)
	}
}
