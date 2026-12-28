package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSearchTokenHitsFollowOwnership(t *testing.T) {
	rt, _ := newTestRouter(t)
	cases := []struct {
		name      string
		who       string
		abilities []string
		owner     string
		want      bool
	}{
		{"own token", "u1", []string{AbilityRead}, "u1", true},
		{"another user's token", "u1", []string{AbilityRead}, "u2", false},
		{"system token, not root", "u1", []string{AbilityRead}, "", false},
		{"root sees another's", "u1", []string{AbilityRoot}, "u2", true},
	}
	for _, c := range cases {
		a := &searchAuthorizer{rt: rt, r: httptest.NewRequest("GET", "/api/v1/search", nil), abilities: c.abilities,
			caller: &refCaller{principalType: store.PrincipalTypeUser, principalID: c.who}}
		if got := a.Allowed(searchPrefixToken, c.owner, AbilityRead); got != c.want {
			t.Errorf("%s: allowed=%v want %v", c.name, got, c.want)
		}
	}
}

func TestSearchApprovalHitUnknownIDIsHidden(t *testing.T) {
	rt, _ := newTestRouter(t)
	a := &searchAuthorizer{rt: rt, r: httptest.NewRequest("GET", "/api/v1/search", nil),
		caller: &refCaller{principalType: store.PrincipalTypeUser, principalID: "u1"}}
	if a.Allowed(searchPrefixApproval, "missing", AbilityRead) {
		t.Fatal("unknown approval must stay hidden")
	}
}

// A sign-in link session is not a person at the keyboard, so it must not list other people's tokens.
func TestSearchTokenHitsHiddenFromLinkSession(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	uid, _ := tempRootUser(t, db, "searchlink@example.com")
	_, ids, err := rt.mintOwnedToken(ctx, uid, "link", []string{AbilityRoot}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	tok, err := rt.sessions.createPinned(ids.legacyID, []string{AbilityRoot}, "link")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/v1/search", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: tok}) //nolint:gosec // request cookie
	a := &searchAuthorizer{rt: rt, r: req, abilities: []string{AbilityRoot},
		caller: &refCaller{principalType: store.PrincipalTypeUser, principalID: uid}}
	if a.Allowed(searchPrefixToken, "someone-else", AbilityRead) {
		t.Fatal("link session saw another user's token")
	}
}
