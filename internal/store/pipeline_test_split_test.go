package store

import (
	"context"
	"testing"
	"time"
)

func TestPipelineTestTimingsSkipUntrustedRuns(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	record := testHistorySeed(t, db, "p1")
	lim := PipelineTestHistoryLimits{MaxCases: 10, KeepRuns: 10, MaxRows: 100, MaxTotalRows: 100}
	record(PipelineRun{ID: "r1", Number: 1, Ref: "main"}, 1, lim)
	record(PipelineRun{ID: "r2", Number: 2, Ref: "pr", PRNumber: 4, TriggerKind: "pull_request"}, 3, lim)
	got, err := db.TrustedPipelineTestTimings(ctx, "p1", "test", "")
	if err != nil {
		t.Fatal(err)
	}
	all := 0
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pipeline_tests`).Scan(&all); err != nil {
		t.Fatal(err)
	}
	if len(got) >= all {
		t.Fatalf("pull request tests used: %d of %d (%v)", len(got), all, got)
	}
	first := PipelineTestSplit{Shards: map[string]int{"a": 1}}
	if _, err := db.SharePipelineTestSplit(ctx, "r1", "test", first, time.Now()); err != nil {
		t.Fatal(err)
	}
	shared, err := db.SharePipelineTestSplit(ctx, "r1", "test", PipelineTestSplit{Shards: map[string]int{"a": 2}}, time.Now())
	if err != nil || shared.Shards["a"] != 1 {
		t.Fatalf("shared = %v, %v", shared, err)
	}
}
