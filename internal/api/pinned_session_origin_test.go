package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPinnedSessionEndsWithItsTokenOnEveryRoute(t *testing.T) {
	ctx := context.Background()
	cases := map[string]func(t *testing.T, rt *Router, db *store.DB, tokenID string){
		"revoked": func(t *testing.T, _ *Router, db *store.DB, id string) {
			if err := db.RevokeAPIToken(ctx, id); err != nil {
				t.Fatal(err)
			}
		},
		"expired": func(t *testing.T, _ *Router, db *store.DB, id string) {
			if _, err := db.ExecContext(ctx, `UPDATE api_tokens SET expires_at = ? WHERE id = ?`, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano), id); err != nil {
				t.Fatal(err)
			}
		},
		"rotated within grace": func(t *testing.T, rt *Router, _ *store.DB, id string) {
			if err := rt.tokenStateUpdate(ctx, tokenStateRotation, func(m map[string]int64) { m[id] = time.Now().Add(time.Hour).Unix() }); err != nil {
				t.Fatal(err)
			}
		},
		"network limit added": func(t *testing.T, _ *Router, db *store.DB, id string) {
			if err := db.SetAPITokenNetworks(ctx, id, []string{"10.0.0.0/8"}); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, end := range cases {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			uid, _ := tempRootUser(t, db, "origin@example.com")
			_, ids, err := rt.mintOwnedToken(ctx, uid, "link", []string{AbilityRoot}, time.Now().Add(time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			tok, err := rt.sessions.createPinned(ids.legacyID, []string{AbilityRoot}, "link")
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: tok}) //nolint:gosec // request cookie
			session := func() int {
				rec := httptest.NewRecorder()
				rt.Handler().ServeHTTP(rec, req.Clone(ctx))
				return rec.Code
			}
			if code := session(); code != http.StatusOK {
				t.Fatalf("before = %d", code)
			}
			if _, _, _, err := rt.resolveCaller(ctx, req); err != nil {
				t.Fatalf("stream recheck before: %v", err)
			}
			end(t, rt, db, ids.legacyID)
			if _, _, _, err := rt.resolveCaller(ctx, req); err == nil {
				t.Fatal("stream recheck still passes")
			}
			if code := session(); code != http.StatusUnauthorized {
				t.Fatalf("after = %d, want 401", code)
			}
			if _, ok, err := rt.sessions.getPinnedCtx(ctx, tok); ok || err != nil {
				t.Fatal("ended session row kept")
			}
		})
	}
}
