package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestOpenInviteAccountsStartUnverified(t *testing.T) {
	h := newSCIMHarness(t)
	cases := []struct {
		name       string
		bound      string
		email      string
		unverified bool
	}{
		{"open link account is unverified", "", "typed@example.com", true},
		{"email bound invite account is verified", "bound@example.com", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inv := store.TeamInvite{TeamID: store.DefaultTeamID, Role: store.TeamRoleViewer, Email: tc.bound}
			req := acceptTeamInviteRequest{Email: tc.email, Password: "correct-horse-battery-staple-9"}
			r := httptest.NewRequest(http.MethodPost, "/api/v1/team-invites/accept", nil)
			acc, code, msg := h.rt.inviteAccepter(r, inv, req)
			if code != 0 {
				t.Fatalf("accept: %d %s", code, msg)
			}
			got, err := h.db.GetUserByID(context.Background(), acc.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.EmailUnverified != tc.unverified {
				t.Fatalf("EmailUnverified = %v, want %v", got.EmailUnverified, tc.unverified)
			}
		})
	}
}

func TestAdoptByEmailRefusesUnverifiedAccount(t *testing.T) {
	h := newSCIMHarness(t)
	ctx := context.Background()
	u := store.User{ID: "user_typed", Email: "typed@example.com", DisplayName: "typed", Abilities: []string{AbilityRead}, EmailUnverified: true}
	if err := h.db.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	post := func() int {
		return h.do(http.MethodPost, "/Users", h.token, `{"schemas":["`+testSCIMUserSchema+`"],"userName":"typed@example.com","externalId":"ext-typed","emails":[{"value":"typed@example.com","primary":true}],"active":true}`).Code
	}
	cases := []struct {
		name   string
		verify bool
		want   int
	}{
		{"unverified account is not adopted", false, http.StatusConflict},
		{"verified account is adopted", true, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.verify {
				v, ok := h.rt.auth.(emailVerifier)
				if !ok {
					t.Fatal("auth store cannot mark an email verified")
				}
				if err := v.MarkUserEmailVerified(ctx, u.ID); err != nil {
					t.Fatal(err)
				}
			}
			if got := post(); got != tc.want {
				t.Fatalf("SCIM POST = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestSAMLNeverLinksUnverifiedByEmail(t *testing.T) {
	h := newSAMLHarness(t, map[string]any{"jit_provisioning": false})
	u := store.User{ID: "user_typed", Email: "typed@example.com", DisplayName: "typed", Abilities: []string{AbilityRead}, EmailUnverified: true}
	if err := h.db.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	id, flow := h.start()
	wantSAMLError(t, h.post(flow, h.respond(id, "nid-typed", "typed@example.com")), samlErrEmailInUse)
}
