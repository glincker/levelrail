package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestServerSnapshots_RetentionKeepsPinnedAndNewest(t *testing.T) {
	t.Parallel()
	db, ctx := openTestDB(t), context.Background()
	now := time.Now()
	add := func(age time.Duration, pinned bool) int64 {
		id, err := db.AddServerSnapshot(ctx, ServerSnapshot{At: now.Add(-age), Hash: "h", Pinned: pinned, Doc: []byte("d")})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	pinned := add(100*time.Hour, true)
	old := add(90*time.Hour, false)
	extra := add(2*time.Hour, false)
	recent := add(time.Hour, false)
	// Older than the cutoff, but the newest row.
	newest := add(80*time.Hour, false)

	if err := db.PruneServerSnapshots(ctx, now.Add(-24*time.Hour), 2); err != nil {
		t.Fatal(err)
	}
	for id, kept := range map[int64]bool{pinned: true, old: false, extra: false, recent: true, newest: true} {
		_, err := db.GetServerSnapshot(ctx, id)
		if kept != (err == nil) || (!kept && !errors.Is(err, ErrServerSnapshotNotFound)) {
			t.Errorf("snapshot %d: kept = %v, err = %v", id, kept, err)
		}
	}
}

func TestServerSnapshots_ListAndUpdate(t *testing.T) {
	t.Parallel()
	db, ctx := openTestDB(t), context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 3 {
		if _, err := db.AddServerSnapshot(ctx, ServerSnapshot{At: base.Add(time.Duration(i) * time.Hour), Hash: "h", Doc: []byte("d")}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListServerSnapshots(ctx, 3, time.Time{}, 10)
	if err != nil || len(got) != 2 || got[0].ID != 2 || got[0].Doc != nil {
		t.Fatalf("before: %+v %v", got, err)
	}
	got, err = db.ListServerSnapshots(ctx, 0, base.Add(90*time.Minute), 1)
	if err != nil || len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("until: %+v %v", got, err)
	}
	label := "v1"
	if err := db.UpdateServerSnapshot(ctx, 1, &label, nil); err != nil {
		t.Fatal(err)
	}
	row, err := db.GetServerSnapshot(ctx, 1)
	if err != nil || row.Label != "v1" || row.Pinned || string(row.Doc) != "d" {
		t.Fatalf("update: %+v %v", row, err)
	}
	if err := db.UpdateServerSnapshot(ctx, 99, &label, nil); !errors.Is(err, ErrServerSnapshotNotFound) {
		t.Errorf("missing row: %v", err)
	}
}
