package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/accesspolicy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	instancePolicyPath = "/api/v1/security/session-policy/instance"
	effectivePath      = "/api/v1/security/session-policy/effective"
)

func setSessionLimit(t *testing.T, rt *Router, key string, value any) {
	t.Helper()
	if _, err := rt.runtimeSettings.Set(context.Background(), key, jsonOf(value), "test"); err != nil {
		t.Fatalf("set %s: %v", key, err)
	}
}

func ageSessions(t *testing.T, db *store.DB, by time.Duration) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), `UPDATE theauth_sessions SET created_at = ?`, time.Now().Add(-by).UnixMicro()); err != nil {
		t.Fatal(err)
	}
}

func ageActivity(t *testing.T, db *store.DB, by time.Duration) {
	t.Helper()
	ctx := context.Background()
	if err := db.FlushTouches(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE session_activity SET last_seen_at = ?`, time.Now().Add(-by).Unix()); err != nil {
		t.Fatal(err)
	}
}

func readStatus(t *testing.T, rt *Router, cookie *http.Cookie, method, path string) sessionStatusResource {
	t.Helper()
	rec := servePolicy(rt, authedRequest(t, cookie, method, path, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	var out sessionStatusResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestInstanceLimitsOnlyTighten(t *testing.T) {
	t.Parallel()
	lim := instanceSessionLimits{Lifetime: 24 * time.Hour, Idle: 8 * time.Hour, RememberDays: 30, MaxPerUser: 3}
	team := accesspolicy.Rules{IdleTimeout: time.Hour, MaxLifetime: 48 * time.Hour, MaxSessions: 5, RequireMFA: true}
	got := team.Tighten(lim.policy(false))
	if got.IdleTimeout != time.Hour || got.MaxLifetime != 24*time.Hour || got.MaxSessions != 3 || !got.RequireMFA {
		t.Fatalf("normal session: %+v", got)
	}
	got = team.Tighten(lim.policy(true))
	if got.IdleTimeout != time.Hour || got.MaxLifetime != 48*time.Hour {
		t.Fatalf("a remembered session escaped the team policy: %+v", got)
	}
	lim.RememberIdle = 168 * time.Hour
	if got := (accesspolicy.Rules{IdleTimeout: 8 * time.Hour}).Tighten(lim.policy(true)); got.IdleTimeout != 8*time.Hour {
		t.Fatalf("the longer kept idle beat the team policy: %+v", got)
	}
	lim.RememberDays = 0
	if got := (accesspolicy.Rules{}).Tighten(lim.policy(true)); got.MaxLifetime != 24*time.Hour || got.IdleTimeout != 8*time.Hour {
		t.Fatalf("remember turned off must fall back to the normal limits: %+v", got)
	}
}

func TestShorterLifetimeEndsLiveSession(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	ageSessions(t, db, 2*time.Hour)
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/auth/session", "")); rec.Code != http.StatusOK {
		t.Fatalf("inside the limit: %d", rec.Code)
	}
	setSessionLimit(t, rt, runtimesettings.KeySessionsMaxLifetime, "1h")
	rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/auth/session", ""))
	if rec.Code != http.StatusUnauthorized || policyCode(rec) != "session_max_lifetime" {
		t.Fatalf("past the new limit: %d %s", rec.Code, rec.Body)
	}
}

func TestExtendMovesIdleButNeverTheLifetime(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	setSessionLimit(t, rt, runtimesettings.KeySessionsIdleTimeout, "1h")
	const status, extend = "/api/v1/auth/session/status", "/api/v1/auth/session/extend"
	readStatus(t, rt, admin, http.MethodPost, extend)
	ageActivity(t, db, 50*time.Minute)

	first := readStatus(t, rt, admin, http.MethodGet, status)
	if first.Reason != "idle" || !first.CanExtend || time.Until(first.EndsAt) > 11*time.Minute {
		t.Fatalf("idle clock: %+v", first)
	}
	if again := readStatus(t, rt, admin, http.MethodGet, status); !again.EndsAt.Equal(first.EndsAt) {
		t.Fatalf("reading the status moved the clock: %v -> %v", first.EndsAt, again.EndsAt)
	}
	if after := readStatus(t, rt, admin, http.MethodPost, extend); time.Until(after.EndsAt) < 55*time.Minute {
		t.Fatalf("extend did not restart the idle clock: %+v", after)
	}

	ageSessions(t, db, 23*time.Hour+50*time.Minute)
	late := readStatus(t, rt, admin, http.MethodPost, extend)
	if late.Reason != "lifetime" || late.CanExtend || time.Until(late.EndsAt) > 11*time.Minute {
		t.Fatalf("extend went past the maximum lifetime: %+v", late)
	}
}

func TestExtendRefusesAnonymousAndTokenSessions(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	loginTestSession(t, rt, db)
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodGet, "/api/v1/auth/session/status"}, {http.MethodPost, "/api/v1/auth/session/extend"}})
	pinned, err := rt.sessions.createPinned("tok_1", []string{AbilityRoot}, "ci")
	if err != nil {
		t.Fatal(err)
	}
	rec := servePolicy(rt, authedRequest(t, &http.Cookie{Name: sessionCookieName, Value: pinned, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}, http.MethodPost, "/api/v1/auth/session/extend", ""))
	if rec.Code == http.StatusOK {
		t.Fatal("a session minted from an API token was extended")
	}
}

func TestInstanceSessionPolicyPut(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	put := func(body string) (int, instanceSessionPolicyConflict) {
		rec := servePolicy(rt, authedRequest(t, admin, http.MethodPut, instancePolicyPath, body))
		var c instanceSessionPolicyConflict
		_ = json.Unmarshal(rec.Body.Bytes(), &c)
		return rec.Code, c
	}
	// A bad field must not leave the good one saved.
	if code, _ := put(`{"max_lifetime":"12h","idle_timeout":"1m","confirm":true}`); code != http.StatusBadRequest {
		t.Fatalf("idle under the floor: %d", code)
	}
	if v := rt.runtimeSettings.Source(context.Background(), runtimesettings.KeySessionsMaxLifetime); v == runtimesettings.SourceSaved {
		t.Fatal("a refused request saved one of its fields")
	}
	if code, _ := put(`{"max_lifetime":"168h","remember_days":3,"confirm":true}`); code != http.StatusBadRequest {
		t.Fatalf("remember shorter than the lifetime: %d", code)
	}
	if code, c := put(`{"max_lifetime":"168h"}`); code != http.StatusConflict || len(c.Reasons) != 1 || c.Reasons[0] != limitReasonWeakens {
		t.Fatalf("longer sessions without confirm: %d %+v", code, c)
	}
	ageSessions(t, db, 2*time.Hour)
	code, c := put(`{"max_lifetime":"1h"}`)
	if code != http.StatusConflict || c.EndsSessions != 1 || len(c.Reasons) != 2 || c.Reasons[1] != limitReasonEndsOwn {
		t.Fatalf("signing yourself out without a warning: %d %+v", code, c)
	}
	if code, _ := put(`{"max_lifetime":"12h","idle_timeout":"","max_concurrent_sessions":2,"confirm":true}`); code != http.StatusOK {
		t.Fatalf("save: %d", code)
	}
	lim, err := rt.sessionLimits(context.Background())
	if err != nil || lim.Lifetime != 12*time.Hour || lim.Idle != 0 || lim.MaxPerUser != 2 {
		t.Fatalf("saved limits: %+v %v", lim, err)
	}
}

func TestRememberedSessionLastsLonger(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	setSessionLimit(t, rt, runtimesettings.KeySessionsRememberDays, 30)
	ctx := context.Background()
	info, ok := rt.libSessions.Lookup(ctx, admin.Value)
	if !ok {
		t.Fatal("no session")
	}
	if err := rt.libSessions.SetSessionExpiry(ctx, admin.Value, time.Now().Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if !rt.markRemembered(ctx, info.LegacyUserID, admin.Value, time.Now()) {
		t.Fatal("not remembered")
	}
	ageSessions(t, db, 3*24*time.Hour)
	ageActivity(t, db, 2*24*time.Hour)
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, effectivePath, "")); rec.Code != http.StatusOK {
		t.Fatalf("remembered session ended early: %d %s", rec.Code, rec.Body)
	}
	setSessionLimit(t, rt, runtimesettings.KeySessionsRememberDays, 0)
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, effectivePath, "")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("turning remember off left the session alive: %d", rec.Code)
	}
}

func TestRevokeAllSessions(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	pinned, err := rt.sessions.createPinned("tok_1", []string{AbilityRead}, "ci")
	if err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/security/sessions/revoke-all"
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodPost, path, `{}`)); rec.Code != http.StatusBadRequest {
		t.Fatalf("no confirm: %d", rec.Code)
	}
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodPost, path, `{"confirm":true}`)); rec.Code != http.StatusOK {
		t.Fatalf("revoke all: %d %s", rec.Code, rec.Body)
	}
	if _, ok := rt.sessions.get(pinned); ok {
		t.Fatal("a session minted from a token survived")
	}
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/auth/session", "")); rec.Code != http.StatusOK {
		t.Fatalf("the caller was signed out too: %d", rec.Code)
	}
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodPost, path, `{"confirm":true,"include_current":true}`)); rec.Code != http.StatusOK {
		t.Fatalf("include current: %d %s", rec.Code, rec.Body)
	}
	if rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, instancePolicyPath, "")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("own session kept: %d", rec.Code)
	}
}

func TestUnreadableSessionRefusesInsteadOfSkippingLimits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, table string }{
		{"library session", "theauth_sessions"},
		{"session minted from a token", "pinned_sessions"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			if tc.table == "pinned_sessions" {
				pinned, err := rt.sessions.createPinned("tok_1", []string{AbilityRead}, "ci")
				if err != nil {
					t.Fatal(err)
				}
				cookie = &http.Cookie{Name: sessionCookieName, Value: pinned} //nolint:gosec // request cookie
			}
			if _, err := db.ExecContext(context.Background(), `ALTER TABLE `+tc.table+` RENAME TO gone_sessions`); err != nil {
				t.Fatal(err)
			}
			req := authedRequest(t, cookie, http.MethodGet, "/api/v1/apps", "")
			if _, err := rt.subjectOf(req); err == nil {
				t.Fatal("a failed read looked like a signed-out caller")
			}
			rec := servePolicy(rt, req)
			if rec.Code != http.StatusServiceUnavailable || policyCode(rec) != "session_policy_unavailable" {
				t.Fatalf("unreadable session: %d %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestRevokeAllFinishesAfterTheClientLeaves(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	other := sessionCookieForTest(t, rt, storeUserForTest(t, db, "other@example.com").ID)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()
	rt.handleRevokeAllSessions(rec, authedRequest(t, admin, http.MethodPost, "/api/v1/security/sessions/revoke-all", `{"confirm":true}`).WithContext(ctx))
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke all: %d %s", rec.Code, rec.Body)
	}
	if _, ok := rt.libSessions.Lookup(context.Background(), other.Value); ok {
		t.Fatal("a dropped connection left another session alive")
	}
	if _, ok := rt.libSessions.Lookup(context.Background(), admin.Value); !ok {
		t.Fatal("the caller's own session was not kept")
	}
}

func TestSessionPastItsLimitsFreesItsPlaceUnderTheCap(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	first := loginTestSession(t, rt, db)
	// The shared admin session is as old as the test run, which can be past the idle limit.
	ageSessions(t, db, 0)
	if err := db.SaveSessionPolicy(context.Background(), store.SessionPolicy{TeamID: store.DefaultTeamID, IdleTimeout: 10 * time.Minute,
		MaxSessions: 1, OnLimit: store.SessionOnLimitReject, UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if rec := servePolicy(rt, authedRequest(t, first, http.MethodGet, "/api/v1/auth/session", "")); rec.Code != http.StatusOK {
		t.Fatalf("first session: %d %s", rec.Code, rec.Body)
	}
	ageSessions(t, db, 2*time.Hour)
	ageActivity(t, db, time.Hour)
	second := loginTestSession(t, rt, db)
	if rec := servePolicy(rt, authedRequest(t, second, http.MethodGet, "/api/v1/auth/session", "")); rec.Code != http.StatusOK {
		t.Fatalf("an idle session blocked a new sign-in: %d %s", rec.Code, rec.Body)
	}
	if _, ok := rt.libSessions.Lookup(context.Background(), first.Value); ok {
		t.Fatal("the session past its limits was not ended")
	}
}

func TestSessionLinkIsNeverRemembered(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	loginTestSession(t, rt, db)
	setSessionLimit(t, rt, runtimesettings.KeySessionsRememberDays, 30)
	ctx := context.Background()
	link, err := rt.libSessions.MintLink(ctx, toLibUser(storeUserForTest(t, db, "linked@example.com")))
	if err != nil {
		t.Fatal(err)
	}
	rec := postSessionLink(rt, "consume", link, "", &http.Cookie{Name: rememberSessionCookie, Value: "1"}) //nolint:gosec // request cookie
	if rec.Code != http.StatusOK {
		t.Fatalf("consume: %d %s", rec.Code, rec.Body)
	}
	info, ok := rt.libSessions.Lookup(ctx, sessionCookieFromRecorder(t, rec).Value)
	if !ok {
		t.Fatal("no session")
	}
	act, err := db.GetSessionActivity(ctx, info.SessionID)
	if err != nil || act.Remembered || time.Until(info.ExpiresAt) > 25*time.Hour {
		t.Fatalf("link session: %+v ends %v, %v", act, info.ExpiresAt, err)
	}
}

func keepSession(t *testing.T, rt *Router, cookie *http.Cookie) {
	t.Helper()
	ctx := context.Background()
	info, ok := rt.libSessions.Lookup(ctx, cookie.Value)
	if !ok {
		t.Fatal("no session")
	}
	if err := rt.libSessions.SetSessionExpiry(ctx, cookie.Value, time.Now().Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if !rt.markRemembered(ctx, info.LegacyUserID, cookie.Value, time.Now()) {
		t.Fatal("not remembered")
	}
}

func TestKeptSessionDefaults(t *testing.T) {
	t.Parallel()
	const day = 24 * time.Hour
	for _, tc := range []struct {
		name      string
		age, idle time.Duration
		code      string
	}{
		{"past the normal lifetime", 3 * day, 6 * day, ""},
		{"idle too long", 9 * day, 8 * day, "session_idle_timeout"},
		{"hard cap however active", 31 * day, time.Minute, "session_max_lifetime"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			admin := loginTestSession(t, rt, db)
			keepSession(t, rt, admin)
			ageSessions(t, db, tc.age)
			ageActivity(t, db, tc.idle)
			rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, effectivePath, ""))
			if tc.code == "" && rec.Code != http.StatusOK {
				t.Fatalf("ended early: %d %s", rec.Code, rec.Body)
			}
			if tc.code != "" && (rec.Code != http.StatusUnauthorized || policyCode(rec) != tc.code) {
				t.Fatalf("want %s: %d %s", tc.code, rec.Code, rec.Body)
			}
		})
	}
}

func TestShortenedLimitsLeaveRememberingOff(t *testing.T) {
	t.Parallel()
	for _, key := range []string{runtimesettings.KeySessionsMaxLifetime, runtimesettings.KeySessionsIdleTimeout} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			admin := loginTestSession(t, rt, db)
			setSessionLimit(t, rt, key, "12h")
			rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, instancePolicyPath, ""))
			var page instanceSessionPolicyResource
			if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || rec.Code != http.StatusOK || page.RememberDays != 0 {
				t.Fatalf("unchosen remember_days: %d %s %v", rec.Code, rec.Body, err)
			}
			setSessionLimit(t, rt, runtimesettings.KeySessionsRememberDays, 30)
			if lim, err := rt.sessionLimits(context.Background()); err != nil || lim.RememberDays != 30 {
				t.Fatalf("chosen remember_days: %+v %v", lim, err)
			}
		})
	}
}

func TestEnvLifetimeLeavesRememberingOff(t *testing.T) {
	t.Setenv("APP_SESSION_TTL", "12h")
	rt, _ := newTestRouter(t)
	lim, err := rt.sessionLimits(context.Background())
	if err != nil || lim.Lifetime != 12*time.Hour || lim.RememberDays != 0 {
		t.Fatalf("env lifetime: %+v %v", lim, err)
	}
}

func TestLoweringAnIdleLimitAsksFirst(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		remembered bool
	}{
		{"idle_timeout", `{"idle_timeout":"1h"}`, false},
		{"remember_idle", `{"remember_idle":"24h"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			admin := loginTestSession(t, rt, db)
			setSessionLimit(t, rt, runtimesettings.KeySessionsRememberDays, 30)
			other := sessionCookieForTest(t, rt, storeUserForTest(t, db, "idle@example.com").ID)
			if tc.remembered {
				keepSession(t, rt, other)
				if _, err := db.ExecContext(context.Background(), `UPDATE session_activity SET last_seen_at = ? WHERE remembered = 1`, time.Now().Add(-48*time.Hour).Unix()); err != nil {
					t.Fatal(err)
				}
			} else {
				ageSessions(t, db, 2*time.Hour)
			}
			rec := servePolicy(rt, authedRequest(t, admin, http.MethodPut, instancePolicyPath, tc.body))
			var c instanceSessionPolicyConflict
			if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || rec.Code != http.StatusConflict || c.EndsSessions != 1 {
				t.Fatalf("no warning: %d %s %v", rec.Code, rec.Body, err)
			}
		})
	}
}
