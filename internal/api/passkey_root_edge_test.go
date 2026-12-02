package api

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestLastRootPasskeyCannotBeRemoved(t *testing.T) {
	rt, db := newTestRouter(t)
	_ = loginTestSession(t, rt, db)
	root, _ := db.GetUserByEmail(context.Background(), testAdminUsername)
	plain := storeUserWithAbilitiesForTest(t, db, "plain-pk@example.com", []string{AbilityRead})
	passkeyLookupHook = func(string) bool { return true }
	t.Cleanup(func() { passkeyLookupHook = nil; passkeyCountHook = nil })
	if _, err := rt.runtimeSettings.Set(context.Background(), "security.require_passkey_for_root", []byte("true"), "test"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/", nil)
	count := 1
	passkeyCountHook = func(string) (int, error) { return count, nil }
	if !rt.mfaLib.lastRootPasskey(req, root.ID) {
		t.Fatal("deleting a root's only passkey was allowed")
	}
	if rt.mfaLib.lastRootPasskey(req, plain.ID) {
		t.Fatal("a non-root user was held to the root rule")
	}
	count = 2
	if rt.mfaLib.lastRootPasskey(req, root.ID) {
		t.Fatal("deleting one of two passkeys was refused")
	}
	passkeyCountHook = func(string) (int, error) { return 0, errors.New("boom") }
	if !rt.mfaLib.lastRootPasskey(req, root.ID) {
		t.Fatal("a failed passkey count must refuse the deletion")
	}
}

func TestRootPasskeyRuleWarnsWhenPasskeysUnavailable(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	var buf bytes.Buffer
	rt.logger = slog.New(slog.NewTextHandler(&buf, nil))
	t.Setenv("APP_REQUIRE_PASSKEY_FOR_ROOT", "true")
	rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/apps", ""))
	if rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), errCodePasskeyEnrollmentRequired) {
		t.Fatalf("rule enforced although passkeys are unavailable: %s", rec.Body)
	}
	if !strings.Contains(buf.String(), "passkeys unavailable") {
		t.Fatalf("no warning logged: %s", buf.String())
	}
}

type failingUserList struct{ AuthStore }

func (failingUserList) ListUsers(context.Context) ([]store.User, error) {
	return nil, errors.New("list failed")
}

func TestRootPasskeyRuleUserListFailureRefuses(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	passkeyLookupHook = func(string) bool { return true }
	t.Cleanup(func() { passkeyLookupHook = nil })
	if _, err := rt.runtimeSettings.Set(context.Background(), "security.require_passkey_for_root", []byte("true"), "test"); err != nil {
		t.Fatal(err)
	}
	rt.auth = failingUserList{rt.auth}
	rec := servePolicy(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/apps", ""))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("user list failure = %d, want 503: %s", rec.Code, rec.Body)
	}
}
