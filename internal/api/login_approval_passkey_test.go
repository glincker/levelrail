package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/descope/virtualwebauthn"

	"github.com/glincker/levelrail/internal/store"
)

func (h *mfaHarness) waitingSignIn(id, requesterIP string) {
	h.t.Helper()
	now := time.Now()
	if _, err := h.rt.loginCodes.ReplaceLoginApproval(h.t.Context(), store.LoginApproval{
		ID: id, UserID: h.userID, BrowserHash: hashToken(id), RequesterIP: requesterIP,
		CreatedAt: now, ExpiresAt: now.Add(time.Minute),
	}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *mfaHarness) approvalPasskeyStepUp(k softKey, id string) {
	h.t.Helper()
	rec := h.do(http.MethodPost, "/api/v1/auth/step-up/passkey/begin", "")
	var begin passkeyLoginBeginResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &begin); err != nil {
		h.t.Fatalf("begin = %d %s: %v", rec.Code, rec.Body.String(), err)
	}
	raw, err := json.Marshal(begin.Options)
	if err != nil {
		h.t.Fatal(err)
	}
	opts, err := virtualwebauthn.ParseAssertionOptions(string(raw))
	if err != nil {
		h.t.Fatal(err)
	}
	q := url.Values{"session_id": {begin.SessionID}, "action": {stepUpActionManage}, "app": {loginApprovalStepUpScope(id)}}
	rec = h.do(http.MethodPost, "/api/v1/auth/step-up/passkey/finish?"+q.Encode(),
		virtualwebauthn.CreateAssertionResponse(h.rp(), k.auth, k.cred, *opts))
	if rec.Code != http.StatusOK {
		h.t.Fatalf("finish = %d %s", rec.Code, rec.Body.String())
	}
}

func TestApproveLoginWithPasskey(t *testing.T) {
	const body = `{"step_up":{"method":"passkey"}}`
	h := newMFAHarness(t)
	key := h.registerPasskey("laptop")
	approve := func(id string) int {
		return h.do(http.MethodPost, "/api/v1/auth/login-approvals/"+id+"/approve", body).Code
	}
	status := func(id string) string {
		a, err := h.rt.loginCodes.GetLoginApproval(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return string(a.Status)
	}
	refused := func(name, id string) {
		if code := approve(id); code != http.StatusForbidden {
			t.Fatalf("%s: approve = %d, want 403", name, code)
		}
		if got := status(id); got != string(store.LoginApprovalPending) {
			t.Fatalf("%s: status = %q, want pending", name, got)
		}
	}

	h.waitingSignIn("la_remote", "203.0.113.7")
	h.approvalPasskeyStepUp(key, "la_remote")
	refused("remote sign-in", "la_remote")

	h.waitingSignIn("la_local", "127.0.0.1")
	refused("no proof", "la_local")
	refused("proof for another sign-in", "la_local")
	h.rt.envProtect.grants.issue(h.cookie.Value, "user_other", stepUpActionManage,
		loginApprovalStepUpScope("la_local"), stepUpMethodPasskey, time.Minute, time.Now())
	refused("another user's proof", "la_local")

	h.approvalPasskeyStepUp(key, "la_local")
	if code := approve("la_local"); code != http.StatusNoContent {
		t.Fatalf("approve with passkey = %d, want 204", code)
	}

	// The decided row is replaced by a new one under the same id: the spent proof must not pass again.
	h.waitingSignIn("la_again", "127.0.0.1")
	h.approvalPasskeyStepUp(key, "la_again")
	if !h.rt.envProtect.grants.take(h.cookie.Value, h.userID, stepUpActionManage, loginApprovalStepUpScope("la_again"), time.Now()) {
		t.Fatal("expected a live grant to spend")
	}
	refused("replayed proof", "la_again")
}
