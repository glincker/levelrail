package store

import (
	"context"
	"testing"
	"time"
)

func TestBucketLifecycleRules(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	rules := []BucketLifecycleRule{
		{ID: "a", Prefix: "tmp/", ExpireAfterDays: 7, Enabled: true},
		{ID: "b", Prefix: "", ExpireAfterDays: 90},
	}
	if err := db.ReplaceBucketLifecycleRules(ctx, "bkt_1", rules); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if err := db.ReplaceBucketLifecycleRules(ctx, "bkt_2", rules[:1]); err != nil {
		t.Fatalf("other bucket: %v", err)
	}
	at := time.Now().UTC().Truncate(time.Second)
	if err := db.RecordBucketLifecycleRun(ctx, "bkt_1", "a", 12, "boom", at); err != nil {
		t.Fatalf("record: %v", err)
	}
	got, err := db.ListBucketLifecycleRules(ctx, "bkt_1")
	if err != nil || len(got) != 2 || got[0].ID != "a" || !got[0].Enabled || got[1].Enabled {
		t.Fatalf("list: %+v %v", got, err)
	}
	if got[0].LastDeleted != 12 || got[0].LastError != "boom" || got[0].LastRanAt == nil || !got[0].LastRanAt.Equal(at) {
		t.Fatalf("last run: %+v", got[0])
	}
	// Same id, same prefix and age keeps the record; a changed age resets it.
	next := []BucketLifecycleRule{{ID: "a", Prefix: "tmp/", ExpireAfterDays: 7, Enabled: false}, {ID: "b", Prefix: "", ExpireAfterDays: 30}}
	if err := db.ReplaceBucketLifecycleRules(ctx, "bkt_1", next); err != nil {
		t.Fatalf("replace again: %v", err)
	}
	got, _ = db.ListBucketLifecycleRules(ctx, "bkt_1")
	if got[0].LastDeleted != 12 || got[0].Enabled || got[1].LastRanAt != nil {
		t.Fatalf("carry over: %+v", got)
	}
	if other, _ := db.ListBucketLifecycleRules(ctx, "bkt_2"); len(other) != 1 {
		t.Fatalf("other bucket touched: %+v", other)
	}
	if err := db.ReplaceBucketLifecycleRules(ctx, "bkt_1", nil); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if got, _ = db.ListBucketLifecycleRules(ctx, "bkt_1"); len(got) != 0 {
		t.Fatalf("not cleared: %+v", got)
	}
}
