package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Access reports must show what a token can do now, not what it was minted with.
func TestAuthzDeny_AccessReportsClampTokenToOwner(t *testing.T) {
	rt, db, _ := newAccessTestRouter(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	owner := storeUserForTest(t, db, "lowered@example.com")
	if err := db.UpdateUserAbilities(ctx, owner.ID, []string{AbilityRead}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_stale", Name: "stale token", TokenHash: hashToken("stale-fixture"), Abilities: []string{AbilityRead, AbilityWrite}, CreatedAt: time.Now(), OwnerUserID: owner.ID}); err != nil {
		t.Fatal(err)
	}
	principals, err := rt.loadIAMPrincipals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := findPrincipal(principals, store.PrincipalTypeToken, "tok_stale")
	if !ok || !slices.Equal(p.Abilities, []string{AbilityRead}) {
		t.Fatalf("iam principal abilities = %v, want read only", p.Abilities)
	}
	who := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/main/access/principals", "")
	if who.Code != http.StatusOK {
		t.Fatalf("who = %d %s", who.Code, who.Body.String())
	}
	_, row, found := strings.Cut(who.Body.String(), `"name":"stale token"`)
	row, _, _ = strings.Cut(row, "}")
	if !found || strings.Contains(row, `"`+AbilityWrite+`"`) {
		t.Errorf("database access lists a lost ability: %s", row)
	}
}
