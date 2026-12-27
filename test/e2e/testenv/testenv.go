// Package testenv holds the live-Docker test helpers shared by both
// test/e2e (tests that exercise a real api.Router over HTTP) and
// test/e2e/reconcile (tests that drive the reconciler/Docker runtime
// directly, with no internal/api dependency). Splitting these out keeps
// internal/api out of test/e2e/reconcile's import graph, so a PR that
// only touches internal/api no longer selects that package too.
package testenv

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// OpenLiveStore opens a fresh SQLite store in a temp dir, closed on
// t.Cleanup.
func OpenLiveStore(t *testing.T) *store.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "levelrail.db")
	db, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing store: %v", err)
		}
	})
	return db
}

// SignHMAC returns the hex-encoded HMAC-SHA256 of payload under secret,
// the signature shape every webhook provider under test here uses.
func SignHMAC(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}
