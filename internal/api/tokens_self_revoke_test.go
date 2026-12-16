package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRevokeTokenSelfAndOthers(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	own := mintTokenAs(t, rt, cookie, "own")
	other := mintTokenAs(t, rt, cookie, "other")
	third := mintTokenAs(t, rt, cookie, "third")

	del := func(raw, id string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodDelete, "/api/v1/auth/tokens/"+id, "", raw))
		return rec.Code
	}
	if got := del(own.Token, other.ID); got != http.StatusForbidden {
		t.Fatalf("token revoking another token = %d, want 403", got)
	}
	if !tokenUsable(rt, other.Token) {
		t.Fatal("a refused revoke must leave the other token usable")
	}
	if got := del(own.Token, "self"); got != http.StatusNoContent {
		t.Fatalf("self revoke = %d, want 204", got)
	}
	if tokenUsable(rt, own.Token) {
		t.Fatal("self revoke must end the calling token")
	}
	if got := del(other.Token, other.ID); got != http.StatusNoContent {
		t.Fatalf("revoke by own id = %d, want 204", got)
	}
	if got := del(own.Token, third.ID); got != http.StatusUnauthorized {
		t.Fatalf("revoked token calling = %d, want 401", got)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/auth/tokens/"+third.ID, ""))
	if rec.Code != http.StatusNoContent || tokenUsable(rt, third.Token) {
		t.Fatalf("session revoke of another token = %d, want 204 and revoked", rec.Code)
	}
}
