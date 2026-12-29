package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// errorText drops the per-request id so two refusals can be compared.
func errorText(rec *httptest.ResponseRecorder) string {
	text, _, _ := strings.Cut(rec.Body.String(), `"request_id"`)
	return text
}

func TestInvitePreviewAndFragmentLinks(t *testing.T) {
	rt, db := newTestRouter(t)
	h := rt.Handler()
	sender := storeUserWithAbilitiesForTest(t, db, "sender@example.com", []string{AbilityRoot})
	now := time.Now().UTC()
	for id, ttl := range map[string]time.Duration{"live": time.Hour, "old": -time.Hour} {
		if err := rt.invites.SaveInvite(t.Context(), store.Invite{
			ID: "inv_" + id, Email: id + "@example.com", Role: "viewer", Abilities: []string{AbilityRead},
			TokenHash: hashToken(id), CreatedBy: sender.ID, CreatedAt: now, ExpiresAt: now.Add(ttl),
		}); err != nil {
			t.Fatal(err)
		}
	}
	preview := func(token string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "http://localhost/api/v1/invites/preview", strings.NewReader(`{"token":"`+token+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "127.0.0.1:50000"
		h.ServeHTTP(rec, req)
		return rec
	}

	ok := preview("live")
	if ok.Code != http.StatusOK || !strings.Contains(ok.Body.String(), `"email":"live@example.com"`) {
		t.Fatalf("live preview: %d %s", ok.Code, ok.Body)
	}
	if strings.Contains(ok.Body.String(), "abilities") || strings.Contains(ok.Body.String(), "inv_live") {
		t.Fatalf("preview leaks extra fields: %s", ok.Body)
	}
	unknown, expired := preview("nope"), preview("old")
	if unknown.Code != http.StatusNotFound || unknown.Code != expired.Code || errorText(unknown) != errorText(expired) {
		t.Fatalf("unknown %d %s differs from expired %d %s", unknown.Code, unknown.Body, expired.Code, expired.Body)
	}

	for _, link := range []string{rt.inviteURL(t.Context(), "abc"), rt.passwordResetURL(t.Context(), "abc")} {
		if !strings.Contains(link, "#token=abc") || strings.Contains(link, "?") {
			t.Fatalf("token must be in the fragment: %s", link)
		}
	}

	for _, p := range []string{"/accept-invite", "/reset-password"} {
		rec := gateGet(rt.DashboardAuthGate(h, gateShell()), http.MethodGet, p, "", nil)
		if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Fatalf("%s Referrer-Policy = %q", p, got)
		}
	}
}
