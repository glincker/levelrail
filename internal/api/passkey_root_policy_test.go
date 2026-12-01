package api

import (
	"net/http"
	"strings"
	"testing"
)

func setRootPasskeyRule(t *testing.T, rt *Router, admin *http.Cookie, on string) int {
	t.Helper()
	rec := servePolicy(rt, authedRequest(t, admin, http.MethodPut, "/api/v1/settings/runtime/security.require_passkey_for_root", `{"value":`+on+`}`))
	if rec.Code != http.StatusOK && rec.Code != http.StatusConflict {
		t.Logf("settings write: %d %s", rec.Code, rec.Body)
	}
	if rec.Code == http.StatusConflict && !strings.Contains(rec.Body.String(), errCodeRootPasskeyMissing) {
		t.Fatalf("409 without the code: %s", rec.Body)
	}
	return rec.Code
}

func TestRootPasskeyRule(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	hasKey := false
	passkeyLookupHook = func(string) bool { return hasKey }
	t.Cleanup(func() { passkeyLookupHook = nil })

	if code := setRootPasskeyRule(t, rt, admin, "true"); code != http.StatusConflict {
		t.Fatalf("enabling with an unenrolled root = %d, want 409", code)
	}
	hasKey = true
	if code := setRootPasskeyRule(t, rt, admin, "true"); code != http.StatusOK {
		t.Fatalf("enabling with a passkey = %d, want 200", code)
	}
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/apps", "")); rec.Code == http.StatusForbidden {
		t.Fatalf("root with a passkey was held: %s", rec.Body)
	}
	hasKey = false
	rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/apps", ""))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), errCodePasskeyEnrollmentRequired) {
		t.Fatalf("root with no passkey: %d %s", rec.Code, rec.Body)
	}
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/auth/passkeys", "")); rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), errCodePasskeyEnrollmentRequired) {
		t.Fatal("enrollment route blocked")
	}
}
