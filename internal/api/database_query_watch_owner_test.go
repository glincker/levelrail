package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestWatchOwnerMayQuery(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	abilities := []string{AbilityReadSensitive}
	healthy := storeUserWithAbilitiesForTest(t, db, "healthy@example.test", abilities)
	disabled := storeUserWithAbilitiesForTest(t, db, "disabled@example.test", abilities)
	deleted := storeUserWithAbilitiesForTest(t, db, "deleted@example.test", abilities)
	gone := storeUserWithAbilitiesForTest(t, db, "gone@example.test", abilities)
	if err := rt.authEngine.DisableUser(ctx, disabled.ID); err != nil {
		t.Fatalf("disable user: %v", err)
	}
	if err := db.DeleteUser(ctx, deleted.ID); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	for id, owner := range map[string]string{"tok-ok": healthy.ID, "tok-revoked": healthy.ID, "tok-orphan": gone.ID} {
		if err := db.SaveAPIToken(ctx, store.APIToken{ID: id, Name: id, TokenHash: hashToken(id), Abilities: abilities, OwnerUserID: owner}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.RevokeAPIToken(ctx, "tok-revoked"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteUser(ctx, gone.ID); err != nil {
		t.Fatalf("delete token owner: %v", err)
	}
	cases := []struct {
		name, ptype, pid string
		want             bool
	}{
		{"healthy user", store.PrincipalTypeUser, healthy.ID, true},
		{"disabled user", store.PrincipalTypeUser, disabled.ID, false},
		{"deleted user", store.PrincipalTypeUser, deleted.ID, false},
		{"revoked token", store.PrincipalTypeToken, "tok-revoked", false},
		{"token whose owner is gone", store.PrincipalTypeToken, "tok-orphan", false},
		{"healthy token", store.PrincipalTypeToken, "tok-ok", true},
	}
	for _, c := range cases {
		w := store.DatabaseQueryWatch{DatabaseName: "shop", PrincipalType: c.ptype, PrincipalID: c.pid}
		if got := rt.watchOwnerMayQuery(ctx, w); got != c.want {
			t.Errorf("%s: watchOwnerMayQuery = %v, want %v", c.name, got, c.want)
		}
	}
}
