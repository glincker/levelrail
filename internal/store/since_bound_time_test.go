package store

import (
	"context"
	"testing"
	"time"
)

func TestSinceBoundComparesWithinASecond(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	at := since.Add(500 * time.Millisecond)
	if _, err := db.InsertCleanupRun(ctx, CleanupRun{Target: "t", StartedAt: at, FinishedAt: at}); err != nil {
		t.Fatal(err)
	}
	runs, err := db.ListCleanupRuns(ctx, CleanupRunFilter{Target: "t", Since: since})
	if err != nil || len(runs) != 1 {
		t.Fatalf("list since %s = %d runs, %v, want 1", since, len(runs), err)
	}
}
