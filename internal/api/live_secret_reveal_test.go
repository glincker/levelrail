package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestSecretRevealSettingAppliesLive(t *testing.T) {
	t.Setenv(envSecretReveal, "disabled")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	setting := "/api/v1/settings/runtime/" + runtimesettings.KeySecretReveal
	put := func(body string) int {
		return serve(rt, authedRequest(t, cookie, http.MethodPut, setting, body)).Code
	}
	for _, tc := range []struct {
		name, body string
		code       int
		want       string
	}{
		{"unknown mode", `{"value":"open","confirm_weakening":true}`, http.StatusBadRequest, revealPolicyDisabled},
		{"weaker unconfirmed", `{"value":"step_up"}`, http.StatusBadRequest, revealPolicyDisabled},
		{"weaker with confirm alone", `{"value":"allow","confirm_weakening":true}`, http.StatusForbidden, revealPolicyDisabled},
		{"weaker with a wrong password", `{"value":"allow","confirm_weakening":true,"step_up":{"password":"wrong-password"}}`, http.StatusForbidden, revealPolicyDisabled},
		{"weaker proven", `{"value":"allow","confirm_weakening":true,"step_up":{"password":"` + testAdminPassword + `"}}`, http.StatusOK, revealPolicyAllow},
		{"stronger", `{"value":"step_up"}`, http.StatusOK, revealPolicyStepUp},
	} {
		code := put(tc.body)
		got, valid := rt.revealPolicy(t.Context())
		if code != tc.code || got != tc.want || !valid {
			t.Errorf("%s: code %d policy %s valid %v, want %d %s", tc.name, code, got, valid, tc.code, tc.want)
		}
	}

	entries, err := db.ListAuditEntries(t.Context(), 50, nil, store.AuditEntryFilter{})
	if err != nil || !slices.ContainsFunc(entries, func(e store.AuditEntry) bool {
		return e.Action == AuditActionSettingsChange && strings.Contains(e.Detail, `"old":"disabled","new":"allow"`)
	}) {
		t.Errorf("audit must name the old and new mode: %+v %v", entries, err)
	}

	// The env seed is disabled, so save it as the strongest value over a weaker default.
	t.Setenv(envSecretReveal, "")
	if code := put(`{"value":"disabled"}`); code != http.StatusOK {
		t.Fatalf("strengthen = %d", code)
	}
	del := func(query string) int {
		return serve(rt, authedRequest(t, cookie, http.MethodDelete, setting+query, "")).Code
	}
	if code := del(""); code != http.StatusBadRequest {
		t.Errorf("weaker reset unconfirmed = %d, want 400", code)
	}
	if code := del("?confirm_weakening=true"); code != http.StatusForbidden {
		t.Errorf("weaker reset with confirm alone = %d, want 403", code)
	}
	grant := `{"method":"password","password":"` + testAdminPassword + `","action":"manage","app":"` + secretRevealStepUpApp + `"}`
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/step-up", grant)); rec.Code != http.StatusOK {
		t.Fatalf("step-up = %d %s", rec.Code, rec.Body)
	}
	if code := del("?confirm_weakening=true"); code != http.StatusOK {
		t.Errorf("proven reset = %d, want 200", code)
	}
	if !agentSafetySettingWrite(http.MethodPut, runtimeSettingsPath+runtimesettings.KeySecretReveal) {
		t.Error("an agent token must not change the reveal mode")
	}
}

func TestSecretRevealWeakeningRefusesTokens(t *testing.T) {
	rt, _, tokens := gateFixture(t, "admin", nil)
	path := runtimeSettingsPath + runtimesettings.KeySecretReveal
	body := `{"value":"allow","confirm_weakening":true,"step_up":{"password":"` + testAdminPassword + `"}}`
	rec := gateDo(rt, http.MethodPut, path, tokens["human-root"], body)
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != errCodeStepUpSessionOnly {
		t.Fatalf("token = %d %s, want 403 %s", rec.Code, rec.Body, errCodeStepUpSessionOnly)
	}
}
