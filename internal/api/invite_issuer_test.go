package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func acceptInstanceInviteForTest(t *testing.T, rt *Router, token string) int {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/invites/accept",
		strings.NewReader(acceptInviteBody(token, "a-new-strong-password"))))
	return rec.Code
}

func TestInviteFollowsIssuerAbilities(t *testing.T) {
	rt, db := newTestRouter(t)
	issuer := storeUserWithAbilitiesForTest(t, db, "issuer@x.test", []string{AbilityRoot})
	cookie := sessionCookieForTest(t, rt, issuer.ID)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/invites", createInviteBody("pending@x.test", RoleOperator)))
	var created createInviteResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if err := db.UpdateUserAbilities(context.Background(), issuer.ID, []string{AbilityRead}); err != nil {
		t.Fatal(err)
	}
	if code := acceptInstanceInviteForTest(t, rt, tokenFromResetEmail(t, created.Link)); code != http.StatusBadRequest {
		t.Fatalf("accept = %d, want 400", code)
	}
}

func TestDeletedUserPendingInvitesAreClosed(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	issuer := storeUserWithAbilitiesForTest(t, db, "issuer@x.test", []string{AbilityRoot})
	now := time.Now()
	if err := db.SaveInvite(context.Background(), store.Invite{ID: "inv_del", Email: "pending@x.test",
		Abilities: []string{AbilityRead}, TokenHash: hashToken("pending-token"), CreatedBy: issuer.ID,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/users/"+issuer.ID, ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if code := acceptInstanceInviteForTest(t, rt, "pending-token"); code != http.StatusBadRequest {
		t.Fatalf("accept = %d, want 400", code)
	}
}

func TestTeamInviteFollowsIssuerMembership(t *testing.T) {
	f := newTeamFixture(t)
	code, link := createInvite(t, f, store.TeamRoleAdmin, `{"role":"developer"}`)
	if code != http.StatusCreated {
		t.Fatalf("create = %d", code)
	}
	var adminID string
	if err := f.db.QueryRowContext(context.Background(), `SELECT created_by FROM team_invites WHERE id = ?`, link.ID).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if code, body := teamDo(t, f.rt, http.MethodDelete, "/api/v1/teams/"+teamA+"/members/"+adminID, "", withCookie(f.cookies[store.TeamRoleOwner])); code != http.StatusNoContent {
		t.Fatalf("remove = %d %s", code, body)
	}
	accept := `{"token":"` + link.Token + `","email":"newbie@x.test","password":"` + teamMatrixPassword + `"}`
	if code, _ := teamDo(t, f.rt, http.MethodPost, "/api/v1/team-invites/accept", accept, nil); code != http.StatusBadRequest {
		t.Fatalf("accept = %d, want 400", code)
	}
}

func TestUnusableInviteDoesNotBlockANewOne(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	issuer := storeUserWithAbilitiesForTest(t, db, "issuer@x.test", []string{AbilityRead})
	now := time.Now()
	if err := db.SaveInvite(context.Background(), store.Invite{ID: "inv_old", Email: "pending@x.test",
		Abilities: []string{AbilityRoot}, TokenHash: hashToken("old-token"), CreatedBy: issuer.ID,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/invites", createInviteBody("pending@x.test", RoleOperator)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
}

func TestComplianceRemovalClosesPendingInvites(t *testing.T) {
	rt, db := newTestRouter(t)
	loginTestSession(t, rt, db)
	issuer := storeUserWithAbilitiesForTest(t, db, "issuer@x.test", []string{AbilityRead})
	now := time.Now()
	if err := db.SaveInvite(context.Background(), store.Invite{ID: "inv_rm", Email: "pending@x.test",
		Abilities: []string{AbilityRead}, TokenHash: hashToken("pending-token"), CreatedBy: issuer.ID,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := rt.ComplianceUserRemover().RemoveUser(context.Background(), issuer.ID, "someone"); err != nil {
		t.Fatal(err)
	}
	if code := acceptInstanceInviteForTest(t, rt, "pending-token"); code != http.StatusBadRequest {
		t.Fatalf("accept = %d, want 400", code)
	}
}

func TestOwnerlessTokenTeamInviteFollowsTheToken(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	if err := f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok_issuer", Name: "issuer", TokenHash: hashToken("issuer-token"),
		Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := f.db.CreateTeamInvite(ctx, store.TeamInvite{ID: "tinv_tok", TeamID: teamA, Role: store.TeamRoleViewer,
		TokenHash: hashToken("team-token"), IssuerTokenID: "tok_issuer", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.RevokeAPIToken(ctx, "tok_issuer"); err != nil {
		t.Fatal(err)
	}
	accept := `{"token":"team-token","email":"newbie@x.test","password":"` + teamMatrixPassword + `"}`
	if code, _ := teamDo(t, f.rt, http.MethodPost, "/api/v1/team-invites/accept", accept, nil); code != http.StatusBadRequest {
		t.Fatalf("accept = %d, want 400", code)
	}
}

func TestInviteWithoutASenderIsRefused(t *testing.T) {
	rt, db := newTestRouter(t)
	now := time.Now()
	if err := db.SaveInvite(context.Background(), store.Invite{ID: "inv_none", Email: "pending@x.test",
		Abilities: []string{AbilityRead}, TokenHash: hashToken("pending-token"),
		CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if code := acceptInstanceInviteForTest(t, rt, "pending-token"); code != http.StatusBadRequest {
		t.Fatalf("accept = %d, want 400", code)
	}
}
