package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
