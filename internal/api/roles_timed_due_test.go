package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestMobileAbilitiesDropDueGrant(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "mobdue@example.com")
	if _, err := db.ExecContext(context.Background(), `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, time.Now().Add(-time.Minute).UTC().Format(grantStampLayout), uid); err != nil {
		t.Fatal(err)
	}
	got, ok := rt.mobileAbilitiesFor(context.Background(), uid)
	if ok && slices.Contains(got, AbilityWrite) {
		t.Fatalf("mobile abilities kept a due grant: %v", got)
	}
}

func TestStreamResolveCallerDropsDueGrant(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "streamdue@example.com")
	cookie := sessionCookieForTest(t, rt, uid)
	if _, err := db.ExecContext(context.Background(), `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, time.Now().Add(-time.Minute).UTC().Format(grantStampLayout), uid); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	_, _, abilities, err := rt.resolveCaller(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(abilities, AbilityRoot) {
		t.Fatalf("stream caller kept a due grant: %v", abilities)
	}
}
