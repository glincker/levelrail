package store

import (
	"context"
	"testing"
	"time"
)

func TestBucketUploadWatchCapAndDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)
	for i, id := range []string{"a", "b", "c"} {
		w := BucketUploadWatch{ID: id, BucketID: "bk", Key: "k/" + id, IssuedAt: base.Add(time.Duration(i) * time.Second), ExpiresAt: base.Add(time.Minute)}
		if err := db.AddBucketUploadWatch(ctx, w, 2, 1000); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	rows, err := db.NextBucketUploadWatches(ctx, 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %d, %v; want the cap of 2", len(rows), err)
	}
	for _, r := range rows {
		if r.ID == "a" {
			t.Fatal("the oldest watch survived the cap")
		}
	}
	mod := base.Add(time.Hour)
	if err := db.MarkBucketUploadWatchChecked(ctx, "b", base.Add(time.Minute), &mod, "etag"); err != nil {
		t.Fatalf("mark: %v", err)
	}
	rows, _ = db.NextBucketUploadWatches(ctx, 10)
	if rows[len(rows)-1].ID != "b" || rows[len(rows)-1].LastSeenModified == nil || rows[len(rows)-1].LastSeenETag != "etag" {
		t.Fatalf("checked row should sort last and keep its seen version: %+v", rows)
	}
	if err := db.DeleteBucketUploadWatch(ctx, "b"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := deleteBucketUploadWatchFor(ctx, db, "bk"); err != nil {
		t.Fatalf("delete for bucket: %v", err)
	}
	if rows, _ = db.NextBucketUploadWatches(ctx, 10); len(rows) != 0 {
		t.Fatalf("rows left after bucket cleanup: %d", len(rows))
	}
}

func TestBucketUploadWatchDedupeAndTotalCap(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)
	add := func(id, bucket, key string, i int, ttl time.Duration, total int) {
		t.Helper()
		w := BucketUploadWatch{ID: id, BucketID: bucket, Key: key, IssuedAt: base.Add(time.Duration(i) * time.Second), ExpiresAt: base.Add(ttl)}
		if err := db.AddBucketUploadWatch(ctx, w, 100, total); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	add("a", "b1", "k", 0, time.Minute, 10)
	mod := base.Add(time.Second)
	if err := db.RecordBucketUploadWatchSeen(ctx, "b1", "k", mod, "e1"); err != nil {
		t.Fatalf("record seen: %v", err)
	}
	add("a2", "b1", "k", 1, time.Hour, 10)
	add("a3", "b1", "k", 2, time.Second, 10)
	rows, _ := db.NextBucketUploadWatches(ctx, 10)
	if len(rows) != 1 || !rows[0].ExpiresAt.Equal(base.Add(time.Hour)) || rows[0].LastSeenETag != "e1" {
		t.Fatalf("upsert should keep one row, the later expiry and the seen state: %+v", rows)
	}
	add("b", "b2", "k", 3, 30*time.Second, 10)
	add("c", "b3", "k", 4, time.Minute, 2)
	rows, _ = db.NextBucketUploadWatches(ctx, 10)
	if len(rows) != 2 {
		t.Fatalf("rows = %d; want the global cap of 2", len(rows))
	}
	for _, r := range rows {
		if r.BucketID == "b2" {
			t.Fatal("the watch closest to expiry survived the cap")
		}
	}
}
