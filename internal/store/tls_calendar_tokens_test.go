package store

import (
	"context"
	"testing"
	"time"
)

func TestTLSDigestClaimIsExclusive(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	if ok, err := db.ClaimTLSDigest(ctx, time.Time{}, t0); err != nil || !ok {
		t.Fatalf("first claim: %v %v", ok, err)
	}
	if ok, _ := db.ClaimTLSDigest(ctx, time.Time{}, t0.Add(time.Second)); ok {
		t.Fatal("a second replica must not claim the same week")
	}
	if err := db.ReleaseTLSDigest(ctx, t0, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := db.ClaimTLSDigest(ctx, time.Time{}, t0.Add(time.Minute)); !ok {
		t.Fatal("a released claim can be taken again")
	}
}
