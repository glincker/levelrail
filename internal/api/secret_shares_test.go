package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeShareSecrets struct{ SecretSetter }

func (fakeShareSecrets) SealShare(_, v string) ([]byte, error) { return []byte("sealed:" + v), nil }
func (fakeShareSecrets) OpenShare(_ string, b []byte) (string, error) {
	return string(b[len("sealed:"):]), nil
}

func openShare(rt *Router, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/s/"+token, nil)
	req.SetPathValue("token", token)
	req.RemoteAddr = "192.0.2.10:1234"
	rec := httptest.NewRecorder()
	rt.handleOpenSecretShare(rec, req)
	return rec
}

func TestPublicSecretShareOpensOnceWithUniform404(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rt := &Router{apps: db, secrets: fakeShareSecrets{}, logger: slog.New(slog.DiscardHandler)}
	now := time.Now()
	seed := func(id, token string, ttl time.Duration) {
		sealed, _ := fakeShareSecrets{}.SealShare(id, "hunter2")
		if err := db.CreateSecretShare(ctx, store.SecretShare{ID: id, TokenHash: hashShareToken(token), Ciphertext: sealed, OwnerType: "session", OwnerID: "u", Source: "text", CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(ttl)}); err != nil {
			t.Fatal(err)
		}
	}
	seed("a", "tok-live", time.Hour)
	seed("b", "tok-old", -time.Minute)

	// A preview fetch (GET) must not burn the share.
	for range 3 {
		req := httptest.NewRequest(http.MethodGet, "/s/tok-live", nil)
		req.SetPathValue("token", "tok-live")
		req.RemoteAddr = "192.0.2.11:1234"
		rec := httptest.NewRecorder()
		rt.handleShareMetadata(rec, req)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "hunter2") || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("metadata = %d %q", rec.Code, rec.Body.String())
		}
	}
	first := openShare(rt, "tok-live")
	if first.Code != http.StatusOK || first.Header().Get("Cache-Control") != "no-store" || first.Body.String() != "{\"value\":\"hunter2\"}\n" {
		t.Fatalf("first read = %d %q %q", first.Code, first.Header().Get("Cache-Control"), first.Body.String())
	}
	used, expired, unknown := openShare(rt, "tok-live"), openShare(rt, "tok-old"), openShare(rt, "tok-none")
	for name, rec := range map[string]*httptest.ResponseRecorder{"used": used, "expired": expired, "unknown": unknown} {
		if rec.Code != http.StatusNotFound || rec.Body.String() != unknown.Body.String() || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s = %d %q, want the same 404 as unknown", name, rec.Code, rec.Body.String())
		}
	}
}

func TestSecretShareTokenHashIsStable(t *testing.T) {
	if hashShareToken("x") == "x" || hashShareToken("x") == hashShareToken("y") || len(hashShareToken("x")) != 64 {
		t.Fatal("token hash must be a stable sha256 hex digest")
	}
}

func TestSweepExpiredSecretSharesPurgesWithoutListOrCreate(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rt := &Router{apps: db, secrets: fakeShareSecrets{}, logger: slog.New(slog.DiscardHandler)}
	now := time.Now()
	for id, ttl := range map[string]time.Duration{"old": -time.Minute, "live": time.Hour} {
		if err := db.CreateSecretShare(ctx, store.SecretShare{ID: id, TokenHash: hashShareToken(id), Ciphertext: []byte("x"), OwnerType: "session", OwnerID: "u", Source: "text", CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(ttl)}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := rt.SweepExpiredSecretShares(ctx, now); err != nil || n != 1 {
		t.Fatalf("sweep = %d, %v; want 1 purged", n, err)
	}
	if n, _ := rt.SweepExpiredSecretShares(ctx, now); n != 0 {
		t.Fatalf("second sweep purged %d, want 0 (live share kept)", n)
	}
}
