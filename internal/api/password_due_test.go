package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
)

const (
	tempPassword = "temporary-from-the-server-1" //nolint:gosec // test fixture
	ownPassword  = "chosen-by-the-operator-22"   //nolint:gosec // test fixture
)

// flagPassword gives the signed-in test admin a temporary password, as recover-admin does.
func flagPassword(t *testing.T, db *store.DB) store.User {
	t.Helper()
	u, err := db.GetUserByEmail(context.Background(), testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(tempPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetTemporaryPasswordHash(context.Background(), u.ID, string(hash)); err != nil {
		t.Fatal(err)
	}
	u.PasswordChangeDue = true
	return *u
}

func passwordChange(t *testing.T, rt *Router, c *http.Cookie, current, next string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(changePasswordRequest{CurrentPassword: current, NewPassword: next})
	if err != nil {
		t.Fatal(err)
	}
	return servePolicy(rt, authedRequest(t, c, http.MethodPut, "/api/v1/auth/password", string(body)))
}

func TestPasswordDueSessionIsRefusedOnSensitiveRoutes(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	flagPassword(t, db)
	for _, route := range []string{
		"GET /api/v1/apps", "GET /api/v1/shell", "GET /api/v1/auth/tokens", "POST /api/v1/auth/tokens",
		"POST /api/v1/auth/session-links", "POST /api/v1/auth/login-links", "POST /api/v1/auth/cli-pairing",
		"POST /api/v1/auth/device/AAAA-0000/approve", "POST /api/v1/auth/2fa/setup",
		"POST /api/v1/auth/passkeys/begin", "POST /api/v1/auth/sessions/revoke-others",
		"PATCH /api/v1/auth/profile", "GET /oauth/authorize", "POST /mcp",
	} {
		method, path, _ := strings.Cut(route, " ")
		rec := servePolicy(rt, authedRequest(t, admin, method, path, "{}"))
		if rec.Code != http.StatusForbidden || policyCode(rec) != passwordDueCode {
			t.Errorf("%s: %d %s", route, rec.Code, rec.Body)
		}
	}
}

// Every documented route is refused, so a new one is covered without being listed.
func TestAuthzMatrix_PasswordDueSession(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	flagPassword(t, db)
	h := rt.Handler()
	allowed := 0
	for _, route := range openAPIRoutes {
		path := matrixParamRe.ReplaceAllString(route.Path, "x")
		if _, ok := passwordDueRoutes[route.Method+" "+path]; ok {
			allowed++
			continue
		}
		if path == "/gate/login" {
			continue
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, authedRequest(t, admin, route.Method, path, "{}"))
		if rec.Code != http.StatusForbidden || policyCode(rec) != passwordDueCode {
			t.Fatalf("%s %s: %d %s", route.Method, path, rec.Code, rec.Body)
		}
	}
	if allowed == 0 {
		t.Fatal("no allowed route matched the route table")
	}
	rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/gate/login?rd=https://a.test&state=s", ""))
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || !strings.HasPrefix(loc, "/set-password?redirect=%2Fgate%2Flogin%3Frd%3D") {
		t.Fatalf("gate login: %d %q", rec.Code, loc)
	}
}

func TestPasswordDueEndsOnlyWithARealChange(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	other := loginTestSession(t, rt, db)
	admin, err := loginTestSessionSlow(rt, db)
	if err != nil {
		t.Fatal(err)
	}
	u := flagPassword(t, db)
	due := func() bool {
		t.Helper()
		got, err := db.GetUserByID(context.Background(), u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.PasswordChangeDue
	}
	rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/auth/session", ""))
	var info sessionInfoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil || rec.Code != http.StatusOK || !info.PasswordChangeRequired {
		t.Fatalf("identity: %d %s", rec.Code, rec.Body)
	}
	for name, c := range map[string]struct {
		current, next string
		want          int
	}{
		"same password":  {tempPassword, tempPassword, http.StatusBadRequest},
		"wrong current":  {"not-the-password-1", ownPassword, http.StatusUnauthorized},
		"too short":      {tempPassword, "short", http.StatusBadRequest},
		"empty password": {tempPassword, "", http.StatusBadRequest},
	} {
		if rec := passwordChange(t, rt, admin, c.current, c.next); rec.Code != c.want || !due() {
			t.Errorf("%s: %d %s, due %v", name, rec.Code, rec.Body, due())
		}
	}
	if rec := passwordChange(t, rt, admin, tempPassword, ownPassword); rec.Code != http.StatusNoContent || due() {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/apps", "")); rec.Code != http.StatusOK {
		t.Errorf("after the change: %d %s", rec.Code, rec.Body)
	}
	if rec := servePolicy(rt, authedRequest(t, other, http.MethodGet, "/api/v1/auth/session", "")); rec.Code != http.StatusUnauthorized {
		t.Errorf("other session kept: %d", rec.Code)
	}
}

func TestPasswordDueLoginSaysSo(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	loginTestSession(t, rt, db)
	// flagPassword does not reach the library, which still signs in with the first password.
	flagPassword(t, db)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"`+testAdminUsername+`","password":"`+testAdminPassword+`"}`))
	rec := servePolicy(rt, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"password_change_required":true`) {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
}

// A team that requires two-factor must not lock out a flagged user who has none.
func TestPasswordDueChangeWorksUnderAnMFAPolicy(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	if err := db.SaveSessionPolicy(context.Background(), store.SessionPolicy{TeamID: store.DefaultTeamID, RequireMFA: true, UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	flagPassword(t, db)
	if rec := passwordChange(t, rt, admin, tempPassword, ownPassword); rec.Code != http.StatusNoContent {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
}

// Codes handed out or approved before the reset must not become tokens after it.
func TestPasswordDueStopsOutstandingCodes(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	pairing := newCLIPairing(t, rt, admin)
	mobileStepUp(t, rt, admin)
	phone := newPairing(t, rt, admin)
	started := startDeviceAuth(t, rt, "")
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/auth/device/"+started.UserCode+"/approve", "")); rec.Code != http.StatusNoContent {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	flagPassword(t, db)
	if rec := servePolicy(rt, cliRedeemRequest(pairing.Code, "203.0.113.9")); rec.Code < 400 {
		t.Errorf("cli pairing: %d", rec.Code)
	}
	if rec := serveMobile(rt, pairRequest(phone.Code, "203.0.113.9")); rec.Code < 400 {
		t.Errorf("mobile pairing: %d", rec.Code)
	}
	if rec := pollDeviceToken(t, rt, started.DeviceCode); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "access_denied") {
		t.Errorf("device code: %d %s", rec.Code, rec.Body)
	}
}

// A client approved before the reset must not keep refreshing into new access tokens after it.
func TestPasswordDueStopsMCPRefresh(t *testing.T) {
	o := newMCPOAuthHarness(t)
	first := o.issue()
	flagPassword(t, o.db)
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {o.client}, "refresh_token": {first.RefreshToken}}
	if rec := o.token(form); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_grant") {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body)
	}
	var live int
	if err := o.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM mcp_oauth_grants WHERE revoked_at IS NULL`).Scan(&live); err != nil || live != 0 {
		t.Fatalf("live grants = %d, %v", live, err)
	}
}

// recoverTestAdmin does what recover-admin does while a server is running.
func recoverTestAdmin(t *testing.T, db *store.DB) {
	t.Helper()
	u := flagPassword(t, db)
	fresh, err := db.GetUserByID(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := authengine.RecoverAdmin(context.Background(), db.DB, toLibUser(*fresh), tempPassword); err != nil {
		t.Fatal(err)
	}
}

// racingAuth runs one step between the check of the old password and the write of the new one.
type racingAuth struct {
	AuthStore
	between func()
}

func (a *racingAuth) ReplaceUserPassword(ctx context.Context, id string, checked *string, hash string) error {
	a.between()
	return a.AuthStore.ReplaceUserPassword(ctx, id, checked, hash)
}

func loginStatus(rt *Router, password string) int {
	return servePolicy(rt, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
		strings.NewReader(`{"username":"`+testAdminUsername+`","password":"`+password+`"}`))).Code
}

func passwordDue(t *testing.T, db *store.DB) bool {
	t.Helper()
	u, err := db.GetUserByEmail(context.Background(), testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	return u.PasswordChangeDue
}

func emailedResetToken(t *testing.T, rt *Router, sender *fakeEmailSender) string {
	t.Helper()
	servePolicy(rt, httptest.NewRequest(http.MethodPost, "/api/v1/auth/forgot-password", strings.NewReader(forgotPasswordBody(testAdminUsername))))
	return tokenFromResetEmail(t, waitForSend(t, sender.calls).body)
}

func resetByEmail(rt *Router, token, password string) *httptest.ResponseRecorder {
	return servePolicy(rt, httptest.NewRequest(http.MethodPost, "/api/v1/auth/reset-password",
		strings.NewReader(`{"token":"`+token+`","new_password":"`+password+`"}`)))
}

// A recovery on the server that lands during a change or a reset must win.
func TestPasswordWriteDoesNotOverwriteARecovery(t *testing.T) {
	t.Parallel()
	for name, write := range map[string]func(t *testing.T, rt *Router, db *store.DB, sender *fakeEmailSender, race func()) *httptest.ResponseRecorder{
		"change": func(t *testing.T, rt *Router, db *store.DB, _ *fakeEmailSender, race func()) *httptest.ResponseRecorder {
			admin := loginTestSession(t, rt, db)
			race()
			return passwordChange(t, rt, admin, testAdminPassword, ownPassword)
		},
		"emailed reset": func(t *testing.T, rt *Router, db *store.DB, sender *fakeEmailSender, race func()) *httptest.ResponseRecorder {
			loginTestSession(t, rt, db)
			token := emailedResetToken(t, rt, sender)
			race()
			return resetByEmail(rt, token, ownPassword)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sender := newFakeEmailSender()
			rt, db := newTestRouterWithEmailSender(t, sender)
			rec := write(t, rt, db, sender, func() {
				rt.auth = &racingAuth{AuthStore: rt.auth, between: func() { recoverTestAdmin(t, db) }}
			})
			if rec.Code != http.StatusConflict {
				t.Fatalf("lost write: %d %s", rec.Code, rec.Body)
			}
			if !passwordDue(t, db) {
				t.Error("the recovery's flag was cleared")
			}
			if got := loginStatus(rt, ownPassword); got != http.StatusUnauthorized {
				t.Errorf("sign-in with the lost password: %d", got)
			}
			if got := loginStatus(rt, tempPassword); got != http.StatusOK {
				t.Errorf("sign-in with the recovery password: %d", got)
			}
		})
	}
}

// A change is all or nothing: half of it would leave the temporary password signing in.
func TestPasswordChangeFailuresKeepItDue(t *testing.T) {
	t.Parallel()
	for name, trigger := range map[string]string{
		"library password write": `CREATE TRIGGER t_fail BEFORE INSERT ON theauth_user_passwords BEGIN SELECT RAISE(ABORT, 'disk full'); END`,
		"ending other sessions":  `CREATE TRIGGER t_fail BEFORE UPDATE OF revoked_at ON theauth_sessions BEGIN SELECT RAISE(ABORT, 'disk full'); END`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			loginTestSession(t, rt, db)
			admin, err := loginTestSessionSlow(rt, db)
			if err != nil {
				t.Fatal(err)
			}
			flagPassword(t, db)
			if _, err := db.ExecContext(context.Background(), trigger); err != nil {
				t.Fatal(err)
			}
			if rec := passwordChange(t, rt, admin, tempPassword, ownPassword); rec.Code != http.StatusInternalServerError {
				t.Fatalf("change: %d %s", rec.Code, rec.Body)
			}
			if !passwordDue(t, db) {
				t.Fatal("the change failed but is no longer due")
			}
			if _, err := db.ExecContext(context.Background(), `DROP TRIGGER t_fail`); err != nil {
				t.Fatal(err)
			}
			if rec := passwordChange(t, rt, admin, tempPassword, ownPassword); rec.Code != http.StatusNoContent || passwordDue(t, db) {
				t.Fatalf("retry: %d %s", rec.Code, rec.Body)
			}
		})
	}
}

// What was approved before the change must stay dead after it, when nothing is due any more.
func TestPasswordChangeRetiresApprovedCodes(t *testing.T) {
	t.Parallel()
	rt, db := agentSignInRouter(t, map[string]string{"APP_AGENT_SIGN_IN_ENABLED": "true"})
	admin := loginTestSession(t, rt, db)
	u, err := db.GetUserByEmail(context.Background(), testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	mobileStepUp(t, rt, admin)
	phone := newPairing(t, rt, admin)
	started := startDeviceAuth(t, rt, "")
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/auth/device/"+started.UserCode+"/approve", "")); rec.Code != http.StatusNoContent {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	agentCode := approvedAgentSignIn(t, rt, db, u.ID)
	otherCode := approvedAgentSignIn(t, rt, db, "user_other")
	if rec := passwordChange(t, rt, admin, testAdminPassword, ownPassword); rec.Code != http.StatusNoContent {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if rec := serveMobile(rt, pairRequest(phone.Code, "203.0.113.9")); rec.Code < 400 {
		t.Errorf("phone pairing: %d", rec.Code)
	}
	if rec := pollDeviceToken(t, rt, started.DeviceCode); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "access_denied") {
		t.Errorf("device code: %d %s", rec.Code, rec.Body)
	}
	if rec := agentSignInPost(rt, "token", "192.0.2.1", `{"device_code":"`+agentCode+`"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("agent sign-in: %d", rec.Code)
	}
	other, err := db.AgentSignInByDeviceHash(context.Background(), hashToken(otherCode))
	if err != nil || other.Status != store.AgentSignInApproved {
		t.Errorf("another approver's sign-in was retired: %+v, %v", other, err)
	}
}

// racingCodes runs one step right before codes and links are retired.
type racingCodes struct {
	*store.DB
	before func()
}

func (s racingCodes) RetireApprovedCodes(ctx context.Context, userID string, now time.Time) (int, error) {
	s.before()
	return s.DB.RetireApprovedCodes(ctx, userID, now)
}

// A link used while the reset runs must not leave a session, and an unused one must not open one later.
func TestResetsEndSessionLinks(t *testing.T) {
	t.Parallel()
	for name, reset := range map[string]func(t *testing.T, rt *Router, admin *http.Cookie, token string) *httptest.ResponseRecorder{
		"change": func(t *testing.T, rt *Router, admin *http.Cookie, _ string) *httptest.ResponseRecorder {
			return passwordChange(t, rt, admin, testAdminPassword, ownPassword)
		},
		"emailed reset": func(_ *testing.T, rt *Router, _ *http.Cookie, token string) *httptest.ResponseRecorder {
			return resetByEmail(rt, token, ownPassword)
		},
		"sign out others": func(t *testing.T, rt *Router, admin *http.Cookie, _ string) *httptest.ResponseRecorder {
			return servePolicy(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/auth/sessions/revoke-others", ""))
		},
		"sign out others in the security center": func(t *testing.T, rt *Router, admin *http.Cookie, _ string) *httptest.ResponseRecorder {
			return servePolicy(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/security/sessions/revoke-others", ""))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sender := newFakeEmailSender()
			rt, db := newTestRouterWithEmailSender(t, sender)
			admin := loginTestSession(t, rt, db)
			used, _ := mintSessionLink(t, rt, admin, "")
			unused, _ := mintSessionLink(t, rt, admin, "")
			token := emailedResetToken(t, rt, sender)
			var late *http.Cookie
			rt.apps = racingCodes{DB: db, before: func() {
				late = sessionCookieFromRecorder(t, consumeSessionLinkRequest(t, rt, used.Token))
			}}
			if rec := reset(t, rt, admin, token); rec.Code >= 300 {
				t.Fatalf("reset: %d %s", rec.Code, rec.Body)
			}
			if late == nil {
				t.Fatal("the link was not used during the reset")
			}
			if rec := servePolicy(rt, authedRequest(t, late, http.MethodGet, "/api/v1/auth/session", "")); rec.Code != http.StatusUnauthorized {
				t.Errorf("session opened during the reset: %d", rec.Code)
			}
			if rec := consumeSessionLinkRequest(t, rt, unused.Token); rec.Code < 400 {
				t.Errorf("unused link: %d", rec.Code)
			}
		})
	}
}

// A sign-in between the library reset and the platform write mirrors the old password back.
func TestEmailedResetOutlivesAStaleSync(t *testing.T) {
	t.Parallel()
	sender := newFakeEmailSender()
	rt, db := newTestRouterWithEmailSender(t, sender)
	loginTestSession(t, rt, db)
	u, err := db.GetUserByEmail(context.Background(), testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	token := emailedResetToken(t, rt, sender)
	rt.auth = &racingAuth{AuthStore: rt.auth, between: func() {
		if _, err := rt.libSessions.SyncUser(context.Background(), toLibUser(*u)); err != nil {
			t.Error(err)
		}
	}}
	if rec := resetByEmail(rt, token, ownPassword); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if got := loginStatus(rt, testAdminPassword); got != http.StatusUnauthorized {
		t.Errorf("sign-in with the old password: %d", got)
	}
	if got := loginStatus(rt, ownPassword); got != http.StatusOK {
		t.Errorf("sign-in with the new password: %d", got)
	}
}

// approveMCPCode stores an authorization code userID approved, and reports whether it can still be exchanged.
func approveMCPCode(t *testing.T, db *store.DB, userID string) (live func() bool) {
	t.Helper()
	now := time.Now().Unix()
	if _, err := db.ExecContext(context.Background(), `INSERT INTO mcp_oauth_requests
		(id, client_id, redirect_uri, code_challenge, scopes, resource, created_at, expires_at, user_id, approved, code_hash, code_expires_at)
		VALUES (?, 'c', 'r', 'cc', 's', 'res', ?, ?, ?, 1, ?, ?)`, "req_"+userID, now, now+3600, userID, "hash_"+userID, now+3600); err != nil {
		t.Fatal(err)
	}
	return func() bool {
		t.Helper()
		var expires int64
		if err := db.QueryRowContext(context.Background(), `SELECT code_expires_at FROM mcp_oauth_requests WHERE id = ?`, "req_"+userID).Scan(&expires); err != nil {
			t.Fatal(err)
		}
		return expires > time.Now().Unix()
	}
}

func TestAdminResetsRetireApprovedCodes(t *testing.T) {
	h := newMFAHarness(t)
	h.rt.emailSender = &addressedMail{}
	if err := h.db.SetDashboardURL(t.Context(), "https://dash.example.com"); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ method, path, body string }{
		"two-factor reset":         {http.MethodPost, "/2fa/reset", `{"step_up":{"method":"password","password":"` + testAdminPassword + `"}}`},
		"password change required": {http.MethodPut, "/password-change-required", `{"required":true}`},
	} {
		t.Run(name, func(t *testing.T) {
			u := lifecycleUser(t, h.rt, h.cookie, strings.ReplaceAll(name, " ", "-")+"@example.com")
			if _, err := h.db.ExecContext(t.Context(), `INSERT INTO theauth_totp_secrets (user_id, secret_enc, confirmed_at, created_at, updated_at)
				SELECT engine_id, x'00', 1, 1, 1 FROM authengine_user_map WHERE legacy_id = ?`, u.ID); err != nil {
				t.Fatal(err)
			}
			live := approveMCPCode(t, h.db, u.ID)
			if rec := h.do(tc.method, "/api/v1/users/"+u.ID+tc.path, tc.body); rec.Code >= 300 {
				t.Fatalf("reset: %d %s", rec.Code, rec.Body)
			}
			if live() {
				t.Error("the approved code survived")
			}
		})
	}
}

func TestPasswordChangeRetiresMCPCodes(t *testing.T) {
	o := newMCPOAuthHarness(t)
	code := o.approve(o.cookie, o.authorizeQuery(nil)).Query().Get("code")
	if rec := passwordChange(t, o.rt, o.cookie, testAdminPassword, ownPassword); rec.Code != http.StatusNoContent {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if rec := o.exchange(code); rec.Code != http.StatusBadRequest {
		t.Fatalf("exchange: %d", rec.Code)
	}
}

func TestPasswordChangeDropsEmailedResetLinks(t *testing.T) {
	t.Parallel()
	sender := newFakeEmailSender()
	rt, db := newTestRouterWithEmailSender(t, sender)
	admin := loginTestSession(t, rt, db)
	token := emailedResetToken(t, rt, sender)
	if rec := passwordChange(t, rt, admin, testAdminPassword, ownPassword); rec.Code != http.StatusNoContent {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if rec := resetByEmail(rt, token, "set-by-an-old-link-1"); rec.Code != http.StatusBadRequest {
		t.Fatalf("old link: %d %s", rec.Code, rec.Body)
	}
}

func TestEmailedResetEndsPasswordDueOnlyWithANewPassword(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		password string
		due      bool
	}{
		"the temporary password again": {tempPassword, true},
		"an own password":              {ownPassword, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sender := newFakeEmailSender()
			rt, db := newTestRouterWithEmailSender(t, sender)
			loginTestSession(t, rt, db)
			recoverTestAdmin(t, db)
			token := emailedResetToken(t, rt, sender)
			if rec := resetByEmail(rt, token, tc.password); rec.Code != http.StatusNoContent {
				t.Fatalf("reset: %d %s", rec.Code, rec.Body)
			}
			if got := passwordDue(t, db); got != tc.due {
				t.Errorf("due = %v, want %v", got, tc.due)
			}
		})
	}
}
