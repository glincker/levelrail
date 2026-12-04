package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
		if _, err := db.ScanPipelineTestHistory(ctx, "p1", PipelineTestFilter{}, func(pt PipelineTest, o []PipelineTestObservation) { out[pt.Name] = o }); err != nil {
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

// testHistorySeed creates a pipeline and a recorder of runs with n passing tests on it.
func testHistorySeed(t *testing.T, db *DB, id string) func(run PipelineRun, n int, lim PipelineTestHistoryLimits) {
	t.Helper()
	ctx, now := context.Background(), time.Now().UTC()
	if _, err := db.SavePipeline(ctx, Pipeline{ID: id, AppName: id, Name: "ci", YAML: "a", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	return func(run PipelineRun, n int, lim PipelineTestHistoryLimits) {
		t.Helper()
		run.PipelineID, run.AppName, run.Definition, run.CreatedAt = id, id, "a", now
		if _, err := db.CreatePipelineRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		cases := make([]PipelineTestCase, n)
		for i := range cases {
			cases[i] = PipelineTestCase{Name: fmt.Sprintf("t%d", i), Status: TestPassed}
		}
		if err := db.RecordPipelineTestResults(ctx, id, run.ID, "test", cases, lim, now); err != nil {
			t.Fatal(err)
		}
	}
}

func testHistoryRows(t *testing.T, db *DB, where string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM pipeline_test_results WHERE `+where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPipelineTestHistoryTotalCapSparesQuietPipeline(t *testing.T) {
	db := openTestDB(t)
	lim := PipelineTestHistoryLimits{MaxCases: 50, MaxTotalRows: 40}
	quiet, noisy := testHistorySeed(t, db, "quiet"), testHistorySeed(t, db, "noisy")
	quiet(PipelineRun{ID: "q1", Ref: "main"}, 5, lim)
	for i := range 8 {
		noisy(PipelineRun{ID: fmt.Sprintf("n%d", i), Ref: "main"}, 10, lim)
	}
	if q, all := testHistoryRows(t, db, "pipeline_id = 'quiet'"), testHistoryRows(t, db, "1"); q != 5 || all != 40 {
		t.Fatalf("quiet = %d, total = %d", q, all)
	}
	got := fairEvictions([]testRowCount{{"a", 10}, {"b", 9}, {"c", 2}}, 6)
	if len(got) != 2 || got[0].rows+got[1].rows != 6 || got[0].rows < got[1].rows {
		t.Fatalf("fair evictions: %+v", got)
	}
}

func TestPipelineTestHistoryCapsKeepRecordedRun(t *testing.T) {
	db := openTestDB(t)
	rec := testHistorySeed(t, db, "p1")
	rec(PipelineRun{ID: "r1", Ref: "main"}, 4, PipelineTestHistoryLimits{MaxCases: 50})
	rec(PipelineRun{ID: "r2", Ref: "main"}, 30, PipelineTestHistoryLimits{MaxCases: 50, MaxRows: 20, MaxTotalRows: 10})
	if n := testHistoryRows(t, db, "run_id = 'r2'"); n != 10 {
		t.Fatalf("recorded run rows = %d", n)
	}
}

func TestPipelineTestHistoryKeepsDefaultBranch(t *testing.T) {
	db := openTestDB(t)
	rec := testHistorySeed(t, db, "p1")
	if _, err := db.ExecContext(context.Background(), `INSERT INTO service_git_sources (service_name, repo_url, branch, build_type) VALUES ('p1', 'r', 'main', 'dockerfile')`); err != nil {
		t.Fatal(err)
	}
	lim := PipelineTestHistoryLimits{MaxCases: 5, KeepRuns: 2, MaxRows: 12}
	rec(PipelineRun{ID: "m1", Ref: "refs/heads/main"}, 3, lim)
	rec(PipelineRun{ID: "m2", Ref: "refs/heads/main"}, 3, lim)
	for i := range 6 {
		rec(PipelineRun{ID: fmt.Sprintf("pr%d", i), Ref: fmt.Sprintf("refs/heads/f%d", i), TriggerKind: "pull_request", PRNumber: i + 1}, 3, lim)
	}
	if m, last, all := testHistoryRows(t, db, "run_id IN ('m1','m2')"), testHistoryRows(t, db, "run_id = 'pr5'"), testHistoryRows(t, db, "1"); m != 6 || last != 3 || all != 12 {
		t.Fatalf("main = %d, last = %d, total = %d", m, last, all)
	}
}

func TestPipelineTestHistoryPacedCountAndBoundedScan(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	rec := testHistorySeed(t, db, "p1")
	lim := PipelineTestHistoryLimits{MaxCases: 2000, MaxTotalRows: 2500}
	rec(PipelineRun{ID: "r1", Ref: "main"}, 5, lim)
	rec(PipelineRun{ID: "r2", Ref: "main"}, 5, lim)
	if db.testPrune.pending != 5 {
		t.Fatalf("pending = %d, the total count should wait", db.testPrune.pending)
	}
	// More than one delete batch goes in one prune.
	rec(PipelineRun{ID: "r3", Ref: "main"}, 2000, lim)
	rec(PipelineRun{ID: "r4", Ref: "main"}, 1900, lim)
	if n := testHistoryRows(t, db, "1"); n != 2500 {
		t.Fatalf("rows = %d", n)
	}
	var runs []int
	truncated, err := db.ScanPipelineTestHistory(ctx, "p1", PipelineTestFilter{TestID: 0, MaxRows: 1901}, func(_ PipelineTest, o []PipelineTestObservation) {
		for _, x := range o {
			runs = append(runs, x.RunNumber)
		}
	})
	if err != nil || !truncated || len(runs) != 1901 || slices.Min(runs) != 3 {
		t.Fatalf("bounded scan: %v %v %d", err, truncated, len(runs))
	}
	truncated, err = db.ScanPipelineTestHistory(ctx, "p1", PipelineTestFilter{MaxRows: 2500}, func(PipelineTest, []PipelineTestObservation) {})
	if err != nil || truncated {
		t.Fatalf("exact scan: %v %v", err, truncated)
	}
}
