package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionSandboxExpiry(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	now := time.Now()
	owner := storeUserWithAbilitiesForTest(t, db, "owner@example.com", []string{AbilityRead})
	other := storeUserWithAbilitiesForTest(t, db, "other@example.com", []string{AbilityRead})
	sb := store.Sandbox{
		ID: "sbx_1", Name: "try", OwnerType: store.PrincipalTypeUser, OwnerID: owner.ID,
		Status: sandboxStatusReady, CreatedAt: now.Unix(), ExpiresAt: now.Add(30 * time.Minute).Unix(),
	}
	if err := db.SaveSandbox(ctx, sb); err != nil {
		t.Fatal(err)
	}
	as := func(userID string) *http.Request {
		return authedRequest(t, sessionCookieForTest(t, rt, userID), http.MethodGet, "/api/v1/attention/feed", "")
	}
	items := rt.sandboxExpiryAttentionItems(as(owner.ID), []string{AbilityRead}, now)
	if len(items) != 1 || items[0].Subject != "sbx_1" || items[0].Link != "/sandboxes" {
		t.Fatalf("items = %+v, want one for sbx_1", items)
	}
	if got := rt.sandboxExpiryAttentionItems(as(other.ID), []string{AbilityRead}, now); got != nil {
		t.Fatalf("caller who cannot see the sandbox got %+v", got)
	}
	if got := rt.sandboxExpiryAttentionItems(as(owner.ID), []string{AbilityRead}, now.Add(-2*time.Hour)); got != nil {
		t.Fatalf("outside the warning window: %+v", got)
	}
}
