package store

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testShare(now time.Time) SecretShare {
	return SecretShare{ID: "a", TokenHash: "h1", Ciphertext: []byte("sealed"), OwnerType: "session", OwnerID: "u1", Source: "text", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
}

func TestSecretShareReadsOnce(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now()
	if err := db.CreateSecretShare(ctx, testShare(now)); err != nil {
		t.Fatal(err)
	}
	got, err := db.ConsumeSecretShare(ctx, "h1", now)
	if err != nil || string(got.Ciphertext) != "sealed" {
		t.Fatalf("first read = %v %v", got, err)
	}
	if _, err := db.ConsumeSecretShare(ctx, "h1", now); !errors.Is(err, ErrSecretShareNotFound) {
		t.Fatalf("second read = %v", err)
	}
}

func TestSecretShareExpiredAndPurged(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now()
	if err := db.CreateSecretShare(ctx, testShare(now.Add(-2*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ConsumeSecretShare(ctx, "h1", now); !errors.Is(err, ErrSecretShareNotFound) {
		t.Fatalf("expired read = %v", err)
	}
	if n, err := db.PurgeExpiredSecretShares(ctx, now); err != nil || n != 1 {
		t.Fatalf("purge = %d %v", n, err)
	}
}

func TestSecretShareListAndRevokeAreOwnerScoped(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now()
	if err := db.CreateSecretShare(ctx, testShare(now)); err != nil {
		t.Fatal(err)
	}
	if rows, _ := db.ListSecretShares(ctx, "session", "other", now); len(rows) != 0 {
		t.Fatalf("other owner sees %d", len(rows))
	}
	if err := db.RevokeSecretShare(ctx, "session", "other", "a"); !errors.Is(err, ErrSecretShareNotFound) {
		t.Fatalf("foreign revoke = %v", err)
	}
	rows, err := db.ListSecretShares(ctx, "session", "u1", now)
	if err != nil || len(rows) != 1 || len(rows[0].Ciphertext) != 0 {
		t.Fatalf("list = %v %v", rows, err)
	}
	if err := db.RevokeSecretShare(ctx, "session", "u1", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ConsumeSecretShare(ctx, "h1", now); !errors.Is(err, ErrSecretShareNotFound) {
		t.Fatalf("read after revoke = %v", err)
	}
}

func TestSecretShareConcurrentReadsSucceedOnce(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now()
	if err := db.CreateSecretShare(ctx, testShare(now)); err != nil {
		t.Fatal(err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := db.ConsumeSecretShare(ctx, "h1", now); err == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d reads succeeded, want exactly 1", wins.Load())
	}
}
