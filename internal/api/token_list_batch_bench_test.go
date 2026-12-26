package api

import (
	"context"
	"reflect"
	"strconv"
	"testing"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
)

func seedListTokens(tb testing.TB, rt *Router, db *store.DB, n int) {
	tb.Helper()
	ctx := context.Background()
	if err := BootstrapAdmin(ctx, db, testAdminUsername, testAdminPassword); err != nil {
		tb.Fatal(err)
	}
	users, err := db.ListUsers(ctx)
	if err != nil || len(users) == 0 {
		tb.Fatal(err)
	}
	for i := range n {
		name := "t" + strconv.Itoa(i)
		_, rec, err := rt.authLib.tokens.MintToken(ctx, authengine.MintInput{OwnerLegacyID: users[0].ID, Name: name, Abilities: []string{AbilityRead}})
		if err != nil {
			tb.Fatal(err)
		}
		legacy := store.APIToken{ID: name, Name: name, TokenHash: rec.HashHex, Abilities: rec.Abilities, CreatedAt: rec.CreatedAt, OwnerUserID: users[0].ID}
		if err := db.SaveAPIToken(ctx, legacy); err != nil {
			tb.Fatal(err)
		}
		if err := rt.authLib.tokens.LinkToken(ctx, name, rec.EngineID); err != nil {
			tb.Fatal(err)
		}
	}
}

func BenchmarkTokenList500(b *testing.B) {
	rt, db := newTestRouter(b)
	seedListTokens(b, rt, db, 500)
	for b.Loop() {
		if out, err := rt.libraryListTokens(context.Background(), "", true); err != nil || len(out) < 500 {
			b.Fatal(len(out), err)
		}
	}
}

// The batched list must report what the per-token lookups report.
func TestTokenListBatchMatchesPerToken(t *testing.T) {
	rt, db := newTestRouter(t)
	seedListTokens(t, rt, db, 3)
	ctx := context.Background()
	if err := db.SetAPITokenScope(ctx, store.APITokenScope{TokenID: "t0", TeamID: "team_a", Role: store.TeamRoleViewer}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAPITokenSiteScope(ctx, store.APITokenSiteScope{TokenID: "t1", SiteName: "site"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAPITokenStackScope(ctx, store.APITokenStackScope{TokenID: "t1", StackID: "stk", Verbs: []string{store.StackVerbPlan}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "p1", Name: "p1", Document: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "a1", "p1", store.PrincipalTypeToken, "t2"); err != nil {
		t.Fatal(err)
	}
	out, err := rt.libraryListTokens(ctx, "", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range out {
		base := got
		base.Access = tokenAccess(got.Abilities)
		if want := rt.withPolicyAccess(ctx, base).Access; got.Access != want {
			t.Errorf("%s access = %q, want %q", got.ID, got.Access, want)
		}
		if want := rt.tokenScopeOf(ctx, got.ID); !reflect.DeepEqual(got.Scope, want) {
			t.Errorf("%s scope = %+v, want %+v", got.ID, got.Scope, want)
		}
	}
}
