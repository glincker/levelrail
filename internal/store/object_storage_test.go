package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestBuiltinBucketLifecycle(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer func() { _ = db.Close() }()

	b, err := db.CreateBuiltinBucket(ctx, StorageBucket{ID: "sb_1", Name: "media", BackendBucket: "lr-01"})
	if err != nil {
		t.Fatalf("CreateBuiltinBucket() error = %v", err)
	}
	list, err := db.ListBackupTargets(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("ListBackupTargets() = %v, %v, want built-in rows hidden", list, err)
	}
	if err := db.MarkStorageBucketDeleting(ctx, b.ID, true); err != nil {
		t.Fatalf("MarkStorageBucketDeleting() error = %v", err)
	}
	if err := db.SetStorageBucketState(ctx, b.ID, BucketStateReady, ""); err != nil {
		t.Fatalf("SetStorageBucketState() error = %v", err)
	}
	got, err := db.GetStorageBucket(ctx, b.ID)
	if err != nil || got.State != BucketStateDeleting || !got.Purge || got.BackendBucket != "lr-01" {
		t.Fatalf("GetStorageBucket() = %+v, %v", got, err)
	}
	if err := db.DeleteBuiltinBucket(ctx, b.ID); err != nil {
		t.Fatalf("DeleteBuiltinBucket() error = %v", err)
	}
	if _, err := db.GetBackupTarget(ctx, BuiltinTargetID(b.ID)); err == nil {
		t.Fatal("destination row survived the bucket")
	}
}

func TestBuiltinBucketConditionalStateAndDelete(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer func() { _ = db.Close() }()
	observed, err := db.CreateBuiltinBucket(ctx, StorageBucket{ID: "sb_1", Name: "media", BackendBucket: "lr-01"})
	if err != nil {
		t.Fatalf("CreateBuiltinBucket() error = %v", err)
	}
	if err := db.SetStorageBucketState(ctx, "sb_1", BucketStatePending, "key rotated"); err != nil {
		t.Fatalf("SetStorageBucketState() error = %v", err)
	}
	if err := db.SetStorageBucketStateIf(ctx, observed, BucketStateReady, ""); err != nil {
		t.Fatalf("SetStorageBucketStateIf() error = %v", err)
	}
	if b, _ := db.GetStorageBucket(ctx, "sb_1"); b.State != BucketStatePending || b.StateReason != "key rotated" {
		t.Fatalf("stale write won: %q %q", b.State, b.StateReason)
	}
	if err := db.DeleteBuiltinBucket(ctx, "sb_1"); err != nil {
		t.Fatalf("DeleteBuiltinBucket() error = %v", err)
	}
	if _, err := db.GetBackupTarget(ctx, BuiltinTargetID("sb_1")); !errors.Is(err, ErrBackupTargetNotFound) {
		t.Fatalf("destination row survived: %v", err)
	}
	if _, err := db.GetStorageBucket(ctx, "sb_1"); !errors.Is(err, ErrStorageBucketNotFound) {
		t.Fatalf("bucket row survived: %v", err)
	}
}
