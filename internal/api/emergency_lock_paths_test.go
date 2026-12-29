package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

func lockInstance(t *testing.T, rt *Router, cookie *http.Cookie) {
	t.Helper()
	rec := serveReq(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/security/emergency-lock", lockBody("LOCK", "test")))
	if rec.Code != http.StatusOK && rec.Code != http.StatusMultiStatus {
		t.Fatalf("lock: %d %s", rec.Code, rec.Body)
	}
}

func TestEmergencyLock_RefusesEveryDeployShapedPath(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	rec := serveReq(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/apps", `{"name":"web","image":"nginx:1","port":80}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("seed: %d %s", rec.Code, rec.Body)
	}
	lockInstance(t, rt, admin)
	cases := []struct{ name, method, path, body string }{
		{"create app", http.MethodPost, "/api/v1/apps", `{"name":"api","image":"nginx:1","port":80}`},
		{"update app image", http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"nginx:2","port":80}`},
		{"iac apply", http.MethodPost, "/api/v1/apply", iacRequestBody(t, iacTestDocs, nil)},
		{"stack apply", http.MethodPost, "/api/v1/stacks/x/apply", `{}`},
	}
	for _, c := range cases {
		rec := serveReq(rt, authedRequest(t, admin, c.method, c.path, c.body))
		if rec.Code != http.StatusLocked || !strings.Contains(rec.Body.String(), errCodeEmergencyLocked) {
			t.Errorf("%s under lock: %d %s", c.name, rec.Code, rec.Body)
		}
	}
	// A non-image edit is not a deploy and still works.
	if rec := serveReq(rt, authedRequest(t, admin, http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"nginx:1","port":80}`)); rec.Code == http.StatusLocked {
		t.Errorf("settings-only update was locked: %d", rec.Code)
	}
}

func TestEmergencyLock_SavedOverridesDoNotApply(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	lockInstance(t, rt, admin)
	ctx := withFreezeOverrideNote(context.Background(), "FreezeOverride: earlier")
	held, msg := rt.holdIfFrozen(ctx, "web", deploy.HeldRequest{Kind: deploy.HeldKindGit}, "web:abc", store.DeployAttemptSourceWebhook)
	if !held || !strings.Contains(msg, "refused") {
		t.Fatalf("override pushed a deploy through the lock: %v %q", held, msg)
	}
	hr, _ := json.Marshal(deploy.HeldRequest{FreezeNote: "FreezeOverride: earlier"})
	if !rt.queuedFrozen(context.Background(), store.DeployAttempt{ServiceName: "web", HeldRequest: string(hr)}) {
		t.Fatal("queued attempt with a saved override ran under the lock")
	}
	rt.deploySafety = db
	_, err := rt.approvalFreezeNote(context.Background(), store.DeployApproval{ServiceName: "web", FreezeOverride: "x"})
	var de *deployApprovalDecisionError
	if !errors.As(err, &de) || de.status != http.StatusLocked {
		t.Fatalf("approval with a saved override: %v", err)
	}
	if _, st, ok := rt.refuseComposeReplay(ctx, "web"); ok && st == "" {
		t.Fatal("unreachable")
	}
}

func TestEmergencyLock_RevokesCIExchangeTokensKeepsInternal(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	ctx := context.Background()
	for _, n := range []string{"ci:org/repo@main", AIAssistantTokenName} {
		if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_" + n[:2], Name: n, TokenHash: hashToken("secret-" + n), Abilities: []string{AbilityRead}, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	rec := serveReq(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/security/emergency-lock", lockBody("LOCK", "leak")))
	var res emergencyLockResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if rec.Code != http.StatusOK || res.TokensRevoked < 1 || res.InternalTokensKept != 1 {
		t.Fatalf("result %d %+v", rec.Code, res)
	}
	for name, want := range map[string]int{"secret-ci:org/repo@main": http.StatusUnauthorized, "secret-" + AIAssistantTokenName: http.StatusOK} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
		req.Header.Set("Authorization", "Bearer "+name)
		if got := serveReq(rt, req).Code; got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
	// CI exchanges are refused while locked.
	rec = serveReq(rt, httptest.NewRequest(http.MethodPost, "/api/v1/ci/oidc-exchange", strings.NewReader(`{"app":"web","id_token":"x"}`)))
	if rec.Code == http.StatusOK {
		t.Fatalf("exchange allowed under lock: %d", rec.Code)
	}
}

type lockFailingRevoke struct{ *store.DB }

func (lockFailingRevoke) RevokeAPIToken(context.Context, string) error {
	return errors.New("disk full")
}

func TestEmergencyLock_PartialFailureIsNot200AndIsAudited(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	tok := mintTokenBody(t, rt, admin, `{"name":"ci","abilities":["read"]}`)
	rt.tokens = lockFailingRevoke{db}
	rec := serveReq(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/security/emergency-lock", lockBody("LOCK", "leak")))
	var res emergencyLockResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if rec.Code != http.StatusMultiStatus || res.TokenRevokeFailures < 1 {
		t.Fatalf("partial failure: %d %+v", rec.Code, res)
	}
	rows, _ := db.ListAuditEntries(context.Background(), 10, nil, store.AuditEntryFilter{Action: auditActionLock})
	if len(rows) != 1 || !strings.Contains(rows[0].Detail, "token_revoke_failures") || strings.Contains(rows[0].Detail, tok.Token) {
		t.Fatalf("audit: %+v", rows)
	}
}

type lockFailingCodes struct{ *store.DB }

func (lockFailingCodes) RetireApprovedCodes(context.Context, string, time.Time) (int, error) {
	return 0, errors.New("disk full")
}

func TestEmergencyLock_RetiresCodesOfEveryUser(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	ctx := context.Background()
	other := storeUserForTest(t, db, "other@example.com")
	live := approveMCPCode(t, db, other.ID)
	newCLIPairing(t, rt, admin)
	lock := func() (int, emergencyLockResult) {
		rec := serveReq(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/security/emergency-lock", lockBody("LOCK", "leak")))
		var res emergencyLockResult
		_ = json.Unmarshal(rec.Body.Bytes(), &res)
		return rec.Code, res
	}
	if code, res := lock(); code != http.StatusOK || res.SessionRevokeFailures != 0 {
		t.Fatalf("lock: %d %+v", code, res)
	}
	if live() {
		t.Error("an approved code survived the lock")
	}
	var pairing int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mobile_pairing_codes WHERE used_at IS NULL`).Scan(&pairing); err != nil || pairing != 0 {
		t.Errorf("pairing codes left: %d, %v", pairing, err)
	}
	rt.apps = lockFailingCodes{db}
	if code, res := lock(); code != http.StatusMultiStatus || res.SessionRevokeFailures < 2 {
		t.Errorf("failed clean-up: %d %+v", code, res)
	}
}
