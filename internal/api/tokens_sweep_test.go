package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTokenSweepDryRunApplyKeepsCallerAndRefusesAgent(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	idle := mintTokenAs(t, rt, cookie, "idle-ci")
	mintTokenAs(t, rt, cookie, "idle-deploy")

	// Age the clock so every minted token has been idle for 91 days.
	tokenSweepNow = func() time.Time { return time.Now().Add(91 * 24 * time.Hour) }
	t.Cleanup(func() { tokenSweepNow = time.Now })

	var young tokenSweepResponse
	if code := tokenCall(t, rt, cookie, http.MethodPost, "/api/v1/tokens/sweep", `{"unused_days":120}`, &young); code != http.StatusOK || young.Count != 0 {
		t.Fatalf("120 days: code %d, %+v", code, young)
	}
	var dry tokenSweepResponse
	if code := tokenCall(t, rt, cookie, http.MethodPost, "/api/v1/tokens/sweep", `{"unused_days":90}`, &dry); code != http.StatusOK || !dry.DryRun || dry.Count < 2 || dry.Revoked != 0 {
		t.Fatalf("dry run: code %d, %+v", code, dry)
	}
	if got := listTokenIDs(t, rt, cookie); len(got) < 2 {
		t.Fatalf("dry run must revoke nothing, ids = %v", got)
	}

	// An agent token (even with root) can never sweep.
	agentTok := mintAgent(t, rt, "bot", []string{AbilityRoot}, agentIdentity{Name: "bot"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tokens/sweep", strings.NewReader(`{"unused_days":90,"dry_run":false}`))
	req.Header.Set("Authorization", "Bearer "+agentTok)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Fatalf("agent sweep code = %d, want refusal", rec.Code)
	}

	var applied tokenSweepResponse
	if code := tokenCall(t, rt, cookie, http.MethodPost, "/api/v1/tokens/sweep", fmt.Sprintf(`{"unused_days":90,"dry_run":false,"confirm_count":%d}`, dry.Count), &applied); code != http.StatusOK || applied.Revoked != dry.Count {
		t.Fatalf("apply: code %d, %+v", code, applied)
	}
	var all []tokenResource
	tokenCall(t, rt, cookie, http.MethodGet, "/api/v1/auth/tokens", "", &all)
	for _, tok := range all {
		if tok.ID == idle.ID && tok.Status != tokenStatusRevoked {
			t.Fatalf("token %s status = %q after sweep", tok.ID, tok.Status)
		}
	}
}

func TestSweepTargetsSkipsSelfRecentAndPlatformTokens(t *testing.T) {
	now := time.Now()
	old, recent := now.Add(-100*24*time.Hour), now.Add(-5*24*time.Hour)
	all := []tokenResource{
		{ID: "a", OwnerUserID: "u", Status: tokenStatusActive, CreatedAt: old},
		{ID: "b", OwnerUserID: "u", Status: tokenStatusActive, CreatedAt: old, LastUsedAt: &recent},
		{ID: "self", OwnerUserID: "u", Status: tokenStatusActive, CreatedAt: old},
		{ID: "plat", Status: tokenStatusActive, CreatedAt: old},
		{ID: "gone", OwnerUserID: "u", Status: tokenStatusRevoked, CreatedAt: old},
	}
	got := sweepTargets(all, 90, now, "self")
	if len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("targets = %+v", got)
	}
}
