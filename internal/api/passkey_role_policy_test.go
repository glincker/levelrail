package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestRoleNeedsPasskey(t *testing.T) {
	op, _ := roleAbilities(RoleOperator)
	cases := []struct {
		name string
		abil []string
		req  []string
		want bool
	}{
		{"empty list off", op, nil, false},
		{"operator listed", op, []string{"operator"}, true},
		{"operator not listed", op, []string{"viewer"}, false},
		{"custom abilities exempt", []string{AbilityRead, AbilityDeploy}, []string{"operator", "viewer"}, false},
	}
	for _, tc := range cases {
		if got := roleNeedsPasskey(tc.abil, tc.req); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestRolePasskeyRuleHoldsListedRole(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	hasKey := false
	passkeyLookupHook = func(string) bool { return hasKey }
	t.Cleanup(func() { passkeyLookupHook = nil })
	rec := servePolicy(rt, authedRequest(t, admin, http.MethodPut, "/api/v1/settings/runtime/security.passkey_required_roles", `{"value":["admin"]}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	rec = servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/apps", ""))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), errCodePasskeyEnrollmentRequired) {
		t.Fatalf("listed role without passkey: %d %s", rec.Code, rec.Body)
	}
	hasKey = true
	if rec = servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/apps", "")); rec.Code == http.StatusForbidden {
		t.Fatalf("listed role with passkey held: %s", rec.Body)
	}
}
