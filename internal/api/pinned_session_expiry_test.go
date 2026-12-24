package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPinnedSessionExpiredRowDoesNotLoadAfterRestart(t *testing.T) {
	rt, db := newTestRouter(t)
	rec := store.PinnedSession{TokenHash: hashToken("expired-cookie"), PrincipalID: "tok_x", Abilities: []string{AbilityRead}, DisplayName: "x", CreatedAt: time.Now().Add(-2 * time.Hour), ExpiresAt: time.Now().Add(-time.Hour)}
	if err := db.SavePinnedSession(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	restarted := NewRouter(rt.logger, testBrand(), db)
	if _, ok, err := restarted.sessions.getPinnedCtx(context.Background(), "expired-cookie"); ok || err != nil {
		t.Fatal("expired pinned session loaded after restart")
	}
}

func TestPinnedSessionStoresOnlyTokenHash(t *testing.T) {
	_, db := newTestRouter(t)
	ss := newSessionStore(time.Hour)
	ss.db = db
	tok, err := ss.createPinned("tok_y", []string{AbilityRead}, "y")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetPinnedSession(context.Background(), tok); err == nil {
		t.Fatal("raw cookie value must not be the stored key")
	}
	if _, err := db.GetPinnedSession(context.Background(), hashToken(tok)); err != nil {
		t.Fatalf("hash lookup: %v", err)
	}
}
