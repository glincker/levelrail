package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// Lowering a user's abilities must reach the tokens they already hold, with no role grant involved.
func TestAuthzDeny_TokenFollowsOwnerAbilities(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	owner := storeUserForTest(t, db, "cut@example.com")
	if err := db.UpdateUserAbilities(ctx, owner.ID, []string{AbilityRead, AbilityDeploy}); err != nil {
		t.Fatal(err)
	}
	expires := time.Now().Add(time.Hour)
	raw, _, err := MintAgentAPIToken(ctx, db, "device", []string{AbilityRead, AbilityDeploy}, &expires, agentIdentity{}, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	call := func(raw, ability string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
		req.Header.Set("Authorization", "Bearer "+raw)
		rec := httptest.NewRecorder()
		rt.requireAbility(ability, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })(rec, req)
		return rec.Code
	}
	// The first call imports the token into the auth library, later ones are served from it.
	if got := call(raw, AbilityDeploy); got != http.StatusOK {
		t.Fatalf("before the cut = %d, want 200", got)
	}
	if err := db.UpdateUserAbilities(ctx, owner.ID, []string{AbilityRead}); err != nil {
		t.Fatal(err)
	}
	if got := call(raw, AbilityDeploy); got != http.StatusForbidden {
		t.Errorf("deploy after the cut = %d, want 403", got)
	}
	if got := call(raw, AbilityRead); got != http.StatusOK {
		t.Errorf("read after the cut = %d, want 200", got)
	}
}

func TestClampToOwnerAbilities_TokenOnlyAbilities(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	owner := storeUserForTest(t, db, "only@example.com")
	if err := db.UpdateUserAbilities(ctx, owner.ID, []string{AbilityRead}); err != nil {
		t.Fatal(err)
	}
	got := rt.clampToOwnerAbilities(ctx, owner.ID, []string{AbilityRoot, AbilityRead, AbilitySignInApprove, AbilitySecretsReveal})
	if !slices.Equal(got, []string{AbilityRead, AbilitySignInApprove}) {
		t.Fatalf("clamped = %v", got)
	}
	if got := rt.clampToOwnerAbilities(ctx, "user_missing", []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("unknown owner kept %v", got)
	}
}
