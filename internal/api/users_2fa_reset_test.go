package api

import (
	"net/http"
	"testing"
	"time"
)

func TestResetUserTwoFactor_RefusesSelfAndNeedsStepUp(t *testing.T) {
	h := newMFAHarness(t)
	h.enrollTOTP()
	me, err := h.db.GetUserByEmail(t.Context(), testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"step_up":{"password":"` + testAdminPassword + `","code":"` + h.code(30*time.Second) + `"}}`
	rec := h.do(http.MethodPost, "/api/v1/users/"+me.ID+"/2fa/reset", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("self reset = %d %s", rec.Code, rec.Body.String())
	}
	rec = h.do(http.MethodPost, "/api/v1/users/someone-else/2fa/reset", `{}`)
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "step_up_required" {
		t.Fatalf("no step-up = %d %s", rec.Code, rec.Body.String())
	}
}

func TestResetUserTwoFactor_GrantIsBoundToTarget(t *testing.T) {
	h := newMFAHarness(t)
	h.enrollTOTP()
	body := `{"method":"password","password":"` + testAdminPassword + `","code":"` + h.code(30*time.Second) + `","action":"manage","app":"user-2fa-reset:user-a"}`
	if rec := h.do(http.MethodPost, "/api/v1/auth/step-up", body); rec.Code != http.StatusOK {
		t.Fatalf("step-up = %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.do(http.MethodPost, "/api/v1/users/user-b/2fa/reset", `{}`); rec.Code != http.StatusForbidden || errorCode(t, rec) != "step_up_required" {
		t.Fatalf("grant for another user = %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.do(http.MethodPost, "/api/v1/users/user-a/2fa/reset", `{}`); rec.Code != http.StatusNotFound {
		t.Fatalf("grant for the target = %d %s", rec.Code, rec.Body.String())
	}
}
