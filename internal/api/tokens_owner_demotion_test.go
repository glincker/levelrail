package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func rootOwnedToken(t *testing.T, db *store.DB, ownerID string) string {
	t.Helper()
	expires := time.Now().Add(time.Hour)
	raw, _, err := MintAgentAPIToken(context.Background(), db, "owned", []string{AbilityRoot}, &expires, agentIdentity{}, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A token and a session link minted while the owner was root lose root when the owner does.
func TestAuthzDeny_DemotedOwnerTokenLosesRoot(t *testing.T) {
	for _, tc := range []struct{ name, path, body string }{
		{"abilities", "/abilities", `{"abilities":["read"]}`},
		{"role", "/role", `{"role_id":"role_viewer"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enableAccessRoles(t)
			rt, db := newTestRouter(t)
			admin := loginTestSession(t, rt, db)
			owner := storeUserWithAbilitiesForTest(t, db, "owner@example.com", []string{AbilityRoot})
			raw := rootOwnedToken(t, db, owner.ID)
			own := "/api/v1/users/" + owner.ID

			link, mint := mintSessionLink(t, rt, nil, raw)
			if mint.Code != http.StatusCreated {
				t.Fatalf("mint link: %d %s", mint.Code, mint.Body)
			}
			consumed := consumeSessionLinkRequest(t, rt, link.Token)
			pinned := sessionCookieFromRecorder(t, consumed)

			if rec := roleReq(t, rt, admin, http.MethodPut, own+tc.path, tc.body); rec.Code != http.StatusOK {
				t.Fatalf("demote: %d %s", rec.Code, rec.Body)
			}

			calls := []struct{ method, target, body string }{
				{http.MethodGet, own + "/environment-grants", ""},
				{http.MethodPut, own + "/abilities", `{"abilities":["root"]}`},
				{http.MethodPost, "/api/v1/auth/users", `{"email":"new@example.com","password":"a-real-password","abilities":["root"]}`},
			}
			for _, c := range calls {
				if rec := rootTokenRequest(rt, raw, c.method, c.target, c.body, t); rec.Code != http.StatusForbidden {
					t.Errorf("token %s %s = %d, want 403", c.method, c.target, rec.Code)
				}
				if rec := roleReq(t, rt, pinned, c.method, c.target, c.body); rec.Code != http.StatusForbidden {
					t.Errorf("session link %s %s = %d, want 403", c.method, c.target, rec.Code)
				}
			}
		})
	}
}

// The self-edit refusal covers the account's own token and session link, not only its cookie.
func TestAuthzDeny_OwnTokenCannotEditOwnAccount(t *testing.T) {
	enableAccessRoles(t)
	rt, db := newTestRouter(t)
	bootstrapTestAdmin(t, db)
	owner := storeUserWithAbilitiesForTest(t, db, "self@example.com", []string{AbilityRoot})
	raw := rootOwnedToken(t, db, owner.ID)
	own := "/api/v1/users/" + owner.ID

	if rec := rootTokenRequest(rt, raw, http.MethodPut, own+"/abilities", `{"abilities":["read"]}`, t); rec.Code != http.StatusBadRequest {
		t.Errorf("own abilities = %d, want 400", rec.Code)
	}
	if rec := rootTokenRequest(rt, raw, http.MethodDelete, own, "", t); rec.Code != http.StatusBadRequest {
		t.Errorf("own delete = %d, want 400", rec.Code)
	}
	link, mint := mintSessionLink(t, rt, nil, raw)
	if mint.Code != http.StatusCreated {
		t.Fatalf("mint link: %d %s", mint.Code, mint.Body)
	}
	pinned := sessionCookieFromRecorder(t, consumeSessionLinkRequest(t, rt, link.Token))
	body := `{"role_id":"role_viewer"}`
	if rec := rootTokenRequest(rt, raw, http.MethodPut, own+"/role", body, t); rec.Code != http.StatusBadRequest {
		t.Errorf("own role by token = %d, want 400", rec.Code)
	}
	if rec := roleReq(t, rt, pinned, http.MethodPut, own+"/role", body); rec.Code != http.StatusBadRequest {
		t.Errorf("own role by session link = %d, want 400", rec.Code)
	}
}
