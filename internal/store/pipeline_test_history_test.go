package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestPipelineTestHistoryRecordAndRetention(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if _, err := db.SavePipeline(ctx, Pipeline{ID: "p1", AppName: "web", Name: "ci", YAML: "a", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 4; i++ {
		if _, err := db.CreatePipelineRun(ctx, PipelineRun{ID: fmt.Sprintf("r%d", i), PipelineID: "p1", AppName: "web", Ref: "main", Definition: "a", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	lim := PipelineTestHistoryLimits{MaxCases: 2, KeepRuns: 2, MaxRows: 100, MaxTotalRows: 100}
	record := func(run string, l PipelineTestHistoryLimits, cases ...PipelineTestCase) {
		t.Helper()
		if err := db.RecordPipelineTestResults(ctx, "p1", run, "test", cases, l, now); err != nil {
			t.Fatal(err)
		}
	}
	scan := func() map[string][]PipelineTestObservation {
		t.Helper()
		out := map[string][]PipelineTestObservation{}
		if err := db.ScanPipelineTestHistory(ctx, "p1", PipelineTestFilter{}, func(pt PipelineTest, o []PipelineTestObservation) { out[pt.Name] = o }); err != nil {
			t.Fatal(err)
		}
		return out
	}
	pass := func(n string) PipelineTestCase { return PipelineTestCase{Name: n, Status: TestPassed} }
	fail := func(n string) PipelineTestCase { return PipelineTestCase{Name: n, Status: TestFailed} }

	// Over the case cap the failure survives, and a repeated identity merges as mixed.
	record("r1", lim, pass("a"), pass("b"), fail("c"), pass("c"))
	got := scan()
	if len(got) != 2 || got["b"] != nil || got["c"][0].Status != TestFailed || !got["c"][0].Mixed {
		t.Fatalf("after cap: %+v", got)
	}
	// A retried job in the same run keeps one row and is marked mixed.
	record("r2", lim, fail("a"))
	record("r2", lim, pass("a"))
	if o := scan()["a"]; len(o) != 2 || o[1].Status != TestPassed || !o[1].Mixed {
		t.Fatalf("retry: %+v", o)
	}
	record("r3", lim, pass("a"))
	got = scan()
	if len(got) != 1 || len(got["a"]) != 2 || got["a"][0].RunNumber != 2 {
		t.Fatalf("keep runs: %+v", got)
	}
	var identities int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pipeline_tests`).Scan(&identities); err != nil || identities != 1 {
		t.Fatalf("identities = %d %v", identities, err)
	}
	for name, l := range map[string]PipelineTestHistoryLimits{
		"per pipeline": {MaxCases: 9, MaxRows: 2},
		"instance":     {MaxCases: 9, MaxTotalRows: 2},
	} {
		record("r4", l, pass("a"), pass("z"))
		var rows int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pipeline_test_results`).Scan(&rows); err != nil || rows != 2 {
			t.Fatalf("%s rows = %d %v", name, rows, err)
		}
	}
	latest, err := db.LatestPipelineTestRun(ctx, "p1", "main")
	if err != nil || latest.ID != "r4" {
		t.Fatalf("latest: %+v %v", latest, err)
	}
	if _, err := db.LatestPipelineTestRun(ctx, "p1", "other"); !errors.Is(err, ErrNoPipelineTestResults) {
		t.Fatalf("other ref: %v", err)
	}
	if err := db.DeletePipeline(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if got := scan(); len(got) != 0 {
		t.Fatalf("after delete: %+v", got)
	}
}
