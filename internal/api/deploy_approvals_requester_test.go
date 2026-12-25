package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// failingTokenLookup injects a store failure into the by-id token lookup.
type failingTokenLookup struct{ TokenStore }

func (failingTokenLookup) GetAPITokenByID(context.Context, string) (*store.APIToken, error) {
	return nil, errors.New("injected token store failure")
}

func sessionApprove(t *testing.T, rt *Router, userID, id string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	cookie := sessionCookieForTest(t, rt, userID)
	grantApprovalStepUp(t, rt, cookie, "web")
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-approvals/"+id+"/approve", ""))
	return rec
}

func assertTokenGone(t *testing.T, db *store.DB, id string) {
	t.Helper()
	if _, err := db.GetAPITokenByID(context.Background(), id); !errors.Is(err, store.ErrAPITokenNotFound) {
		t.Fatalf("token %s still present after purge: err = %v", id, err)
	}
}

func purgeTokensForTest(t *testing.T, db *store.DB, kind store.TokenPurgeKind) {
	t.Helper()
	n, err := db.PurgeInactiveAPITokens(context.Background(), kind, time.Now().Add(48*time.Hour), 100, false)
	if err != nil || n == 0 {
		t.Fatalf("purge %s tokens: n = %d, err = %v", kind, n, err)
	}
}

// legacyTokenRequest rewrites a pending row as if a token had requested it
// before the requester column existed.
func legacyTokenRequest(t *testing.T, db *store.DB, id, tokenID string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(),
		`UPDATE deploy_approvals SET requested_by_type = ?, requested_by = ?, requester_user_id = NULL WHERE id = ?`,
		store.PrincipalTypeToken, tokenID, id); err != nil {
		t.Fatalf("rewrite approval as legacy: %v", err)
	}
}

// A root user requests through their own token, revokes and hard deletes it,
// then approves from their session: still their own request.
func TestDeployApproval_PurgedRevokedTokenOwnerSessionForbidden(t *testing.T) {
	rt, db := newTestRouter(t)
	seedProtectedDeployFixture(t, db)
	u := storeUserWithAbilitiesForTest(t, db, "root@example.com", []string{AbilityRoot, AbilityRead, AbilityDeploy})
	plain := seedApprovalToken(t, db, "tok_purged", u.ID)
	id := bearerDeploy(t, rt, plain)
	cookie := sessionCookieForTest(t, rt, u.ID)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/auth/tokens/tok_purged", ""))
	if rec.Code >= 300 {
		t.Fatalf("revoke token: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/tokens/cleanup", `{"older_than_days":0,"confirm":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("cleanup tokens: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	assertTokenGone(t, db, "tok_purged")

	if rec := sessionApprove(t, rt, u.ID, id); rec.Code != http.StatusForbidden {
		t.Fatalf("owner session after token purge: status = %d, want 403; body = %s", rec.Code, rec.Body.String())
	}
}

// The scheduled expiry purge can remove the token while the approval is still pending.
func TestDeployApproval_PurgedExpiredTokenOwnerSessionForbidden(t *testing.T) {
	rt, db := newTestRouter(t)
	seedProtectedDeployFixture(t, db)
	u := storeUserWithAbilitiesForTest(t, db, "u@example.com", []string{AbilityRead, AbilityDeploy})
	soon := time.Now().Add(time.Hour)
	plain := "approval-secret-tok_exp"
	if err := db.SaveAPIToken(context.Background(), store.APIToken{
		ID: "tok_exp", Name: "tok_exp", TokenHash: hashToken(plain), Abilities: []string{AbilityRead, AbilityDeploy},
		CreatedAt: time.Now(), ExpiresAt: &soon, OwnerUserID: u.ID,
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}
	id := bearerDeploy(t, rt, plain)
	purgeTokensForTest(t, db, store.TokenPurgeExpired)
	assertTokenGone(t, db, "tok_exp")

	if rec := sessionApprove(t, rt, u.ID, id); rec.Code != http.StatusForbidden {
		t.Fatalf("owner session after expiry purge: status = %d, want 403; body = %s", rec.Code, rec.Body.String())
	}
}

// A legacy row whose owned token lookup errors must not fall back to the token pair.
func TestDeployApproval_LegacyRowTokenStoreErrorDenies(t *testing.T) {
	rt, db := newTestRouter(t)
	seedProtectedDeployFixture(t, db)
	u := storeUserWithAbilitiesForTest(t, db, "u@example.com", []string{AbilityRead, AbilityDeploy})
	other := storeUserWithAbilitiesForTest(t, db, "o@example.com", []string{AbilityRead, AbilityDeploy})
	seedApprovalToken(t, db, "tok_mirror", u.ID)
	id := requestPendingApproval(t, rt, sessionCookieForTest(t, rt, other.ID))
	legacyTokenRequest(t, db, id, "tok_mirror")
	rt.tokens = failingTokenLookup{rt.tokens}

	if rec := sessionApprove(t, rt, u.ID, id); rec.Code == http.StatusOK {
		t.Fatalf("token store error: status = 200, want a refusal; body = %s", rec.Body.String())
	}
}

func TestDeployApproval_LegacyRowOwnedTokenStillResolved(t *testing.T) {
	rt, db := newTestRouter(t)
	seedProtectedDeployFixture(t, db)
	u := storeUserWithAbilitiesForTest(t, db, "u@example.com", []string{AbilityRead, AbilityDeploy})
	other := storeUserWithAbilitiesForTest(t, db, "o@example.com", []string{AbilityRead, AbilityDeploy})
	seedApprovalToken(t, db, "tok_mirror", u.ID)
	id := requestPendingApproval(t, rt, sessionCookieForTest(t, rt, other.ID))
	legacyTokenRequest(t, db, id, "tok_mirror")

	if rec := sessionApprove(t, rt, u.ID, id); rec.Code != http.StatusForbidden {
		t.Fatalf("legacy owned token, owner session: status = %d, want 403; body = %s", rec.Code, rec.Body.String())
	}
}

// A legacy row whose token is gone cannot prove who stood behind it.
func TestDeployApproval_LegacyRowMissingTokenDenies(t *testing.T) {
	rt, db := newTestRouter(t)
	seedProtectedDeployFixture(t, db)
	u := storeUserWithAbilitiesForTest(t, db, "u@example.com", []string{AbilityRead, AbilityDeploy})
	other := storeUserWithAbilitiesForTest(t, db, "o@example.com", []string{AbilityRead, AbilityDeploy})
	id := requestPendingApproval(t, rt, sessionCookieForTest(t, rt, other.ID))
	legacyTokenRequest(t, db, id, "tok_vanished")

	if rec := sessionApprove(t, rt, u.ID, id); rec.Code != http.StatusForbidden {
		t.Fatalf("legacy row with a missing token: status = %d, want 403; body = %s", rec.Code, rec.Body.String())
	}
}

// The decider's own token lookup failing must refuse, not compare token pairs.
func TestDeployApproval_DeciderTokenStoreErrorDenies(t *testing.T) {
	rt, db := newTestRouter(t)
	seedProtectedDeployFixture(t, db)
	u := storeUserWithAbilitiesForTest(t, db, "u@example.com", []string{AbilityRead, AbilityDeploy})
	id := requestPendingApproval(t, rt, sessionCookieForTest(t, rt, u.ID))
	plain := seedApprovalToken(t, db, "tok_self", u.ID)
	rt.tokens = failingTokenLookup{rt.tokens}

	if rec := bearerApprove(rt, plain, id); rec.Code == http.StatusOK {
		t.Fatalf("decider token store error: status = 200, want a refusal; body = %s", rec.Body.String())
	}
}

func TestDeployApproval_StoresRequesterOwner(t *testing.T) {
	rt, db := newTestRouter(t)
	seedProtectedDeployFixture(t, db)
	u := storeUserWithAbilitiesForTest(t, db, "u@example.com", []string{AbilityRead, AbilityDeploy})
	id := bearerDeploy(t, rt, seedApprovalToken(t, db, "tok_req", u.ID))
	a, err := db.GetDeployApproval(context.Background(), id)
	if err != nil {
		t.Fatalf("GetDeployApproval: %v", err)
	}
	if !a.RequesterRecorded || a.RequesterUserID != u.ID {
		t.Fatalf("requester = (%q, recorded %v), want (%q, true)", a.RequesterUserID, a.RequesterRecorded, u.ID)
	}
}

// Two-person flow: an ownerless CI token requests, the token is later
// purged, and a human approves.
func TestDeployApproval_OwnerlessCITokenPurgedHumanApproves(t *testing.T) {
	rt, db := newTestRouter(t)
	seedProtectedDeployFixture(t, db)
	u := storeUserWithAbilitiesForTest(t, db, "u@example.com", []string{AbilityRead, AbilityDeploy})
	id := bearerDeploy(t, rt, seedApprovalToken(t, db, "tok_ci", ""))
	if err := db.RevokeAPIToken(context.Background(), "tok_ci"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	purgeTokensForTest(t, db, store.TokenPurgeRevoked)
	assertTokenGone(t, db, "tok_ci")

	if rec := sessionApprove(t, rt, u.ID, id); rec.Code != http.StatusOK {
		t.Fatalf("human approving a purged CI token request: status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
}

func TestTokenOwnerOf_FailsClosed(t *testing.T) {
	rt, db := newTestRouter(t)
	if _, err := rt.tokenOwnerOf(context.Background(), "tok_none"); !errors.Is(err, errApprovalOwnerUnknown) {
		t.Fatalf("missing token: err = %v, want errApprovalOwnerUnknown", err)
	}
	seedApprovalToken(t, db, "tok_ci", "")
	if owner, err := rt.tokenOwnerOf(context.Background(), "tok_ci"); err != nil || owner != "" {
		t.Fatalf("ownerless token: owner = %q, err = %v", owner, err)
	}
	rt.tokens = failingTokenLookup{rt.tokens}
	if _, err := rt.tokenOwnerOf(context.Background(), "tok_ci"); err == nil {
		t.Fatal("store error: want an error, got nil")
	}
}

func pendingFor(t *testing.T, db *store.DB, app string) string {
	t.Helper()
	rows, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, app)
	if err != nil || len(rows) != 1 {
		t.Fatalf("pending approvals for %s = %+v, %v; want one", app, rows, err)
	}
	return rows[0].ID
}

// A promote approval needs its requester to keep deploy access to the source app too.
func TestPromoteApprovalRechecksSourceAccess(t *testing.T) {
	for _, lost := range []bool{false, true} {
		rt, db := newTestRouter(t)
		seedBulkPromoteFixture(t, db)
		req := storeUserWithAbilitiesForTest(t, db, "req@example.com", []string{AbilityRead, AbilityDeploy})
		approver := storeUserWithAbilitiesForTest(t, db, "ok@example.com", []string{AbilityRead, AbilityDeploy})
		if rec := serve(rt, authedRequest(t, sessionCookieForTest(t, rt, req.ID), http.MethodPost, promoteStagingPath, `{"to":"env_prod","confirm":true}`)); rec.Code != http.StatusAccepted {
			t.Fatalf("request = %d %s", rec.Code, rec.Body.String())
		}
		id := pendingFor(t, db, "web-production")
		want, image := http.StatusOK, "levelrail/web:2"
		if lost {
			attachTestPolicy(t, db, "deny-source", "Deny", AbilityDeploy, "app:web-staging", store.PrincipalTypeUser, req.ID)
			want, image = http.StatusConflict, "levelrail/web:1"
		}
		cookie := sessionCookieForTest(t, rt, approver.ID)
		grantApprovalStepUp(t, rt, cookie, "web-production")
		if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-approvals/"+id+"/approve", "")); rec.Code != want {
			t.Errorf("lost=%v: approve = %d, want %d: %s", lost, rec.Code, want, rec.Body.String())
		}
		if got := imageOf(t, db, "web-production"); got != image {
			t.Errorf("lost=%v: target runs %s, want %s", lost, got, image)
		}
	}
}

func TestAgentRequestedApprovalsRunOnceApproved(t *testing.T) {
	for _, tc := range []struct{ name, path, body, app string }{
		{"deploy", "/api/v1/apps/web-production/deploys", `{"image":"levelrail/web:2","confirm":true}`, "web-production"},
		{"promote", promoteStagingPath, `{"to":"env_prod","confirm":true}`, "web-production"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, tokens := gateFixture(t, "operate", []string{"dev", "staging", "production", "custom"})
			seedBulkPromoteFixture(t, db)
			if rec := gateDo(rt, http.MethodPost, tc.path, tokens["agent-write"], tc.body); rec.Code != http.StatusAccepted {
				t.Fatalf("request = %d %s", rec.Code, rec.Body.String())
			}
			id := pendingFor(t, db, tc.app)
			if rec := gateDo(rt, http.MethodPost, "/api/v1/deploy-approvals/"+id+"/approve", tokens["human-root"], ""); rec.Code != http.StatusOK {
				t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
			}
			if got := imageOf(t, db, tc.app); got != "levelrail/web:2" {
				t.Errorf("app runs %s, want levelrail/web:2", got)
			}
		})
	}
}

// An undo approval has no source app; it is checked on the app it restores.
func TestPromotionUndoApprovalRuns(t *testing.T) {
	rt, db := newTestRouter(t)
	seedPromotionHistoryFixture(t, db)
	if err := db.SaveEnvironmentPromotion(context.Background(), store.EnvironmentPromotion{
		ID: "prm_1", ProjectID: "proj_1", FromEnvironmentID: "env_b", ToEnvironmentID: "env_prod", ActorName: "ops", CreatedAt: "2026-08-21T00:00:00Z",
		Apps: []store.PromotionApp{{App: "web-gate", FromImage: "levelrail/web:4", ToImage: "levelrail/web:5", Result: promotionResultPromoted}},
	}); err != nil {
		t.Fatal(err)
	}
	rec := serve(rt, authedRequest(t, loginTestSession(t, rt, db), http.MethodPost, "/api/v1/environments/env_prod/promotions/prm_1/undo", `{"confirm":true}`))
	var res promotionUndoResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Pending != 1 {
		t.Fatalf("undo = %d %s", rec.Code, rec.Body.String())
	}
	id := pendingFor(t, db, "web-gate")
	approver := storeUserWithAbilitiesForTest(t, db, "ok@example.com", []string{AbilityRead, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, approver.ID)
	grantApprovalStepUp(t, rt, cookie, "web-gate")
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-approvals/"+id+"/approve", "")); rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	if got := imageOf(t, db, "web-gate"); got != "levelrail/web:4" {
		t.Errorf("app runs %s, want the restored image", got)
	}
}
