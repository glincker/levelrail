package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAuthzDeny_OwnerPolicyFollowsOwnToken(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	owner := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead, AbilityDeploy})
	expires := time.Now().Add(time.Hour)
	raw, _, err := MintAgentAPIToken(ctx, db, "own", []string{AbilityRead}, &expires, agentIdentity{}, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc := `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["app:web"]},` +
		`{"Effect":"Allow","Action":["deploy"],"Resource":["app:other"]}]}`
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_owner", Name: "owner", Document: doc, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_owner", "pol_owner", store.PrincipalTypeUser, owner.ID); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/web/logs", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	if rt.stillAuthorized(ctx, req, AbilityRead, "app:web") {
		t.Error("owner Deny ignored for the owner's token")
	}
	gate := func(resource string) int {
		rec := httptest.NewRecorder()
		rt.requireAbilityForResource(AbilityRead, func(*http.Request) string { return resource },
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })(rec, req)
		return rec.Code
	}
	if got := gate("app:web"); got != http.StatusForbidden {
		t.Errorf("resource gate on the denied app = %d, want 403", got)
	}
	_, tokenID, abilities, err := rt.resolveCaller(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	policies, err := rt.principalPolicies(ctx, store.PrincipalTypeToken, tokenID)
	if err != nil {
		t.Fatal(err)
	}
	if !authorizeResource(abilities, policies, AbilityRead, "app:other") {
		t.Error("another app was refused")
	}
	if authorizeResource(abilities, policies, AbilityDeploy, "app:other") {
		t.Error("owner Allow widened the token")
	}
}
