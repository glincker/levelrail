package telemetry

import (
	"context"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
)

var budgetNow = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

const testFloor = int64(128) << 10

func smallBatches(t *testing.T) {
	t.Helper()
	SetRetentionTuningSource(func() RetentionTuning { return RetentionTuning{BatchRows: 500, SweepBudget: time.Minute} })
	t.Cleanup(func() { retentionTuningSource.Store(nil) })
}

func seedBudgetDB(t *testing.T) *DB {
	t.Helper()
	smallBatches(t)
	db := newTestDB(t)
	db.SetClock(func() time.Time { return budgetNow })
	ctx := context.Background()
	start := budgetNow.Add(-48 * time.Hour)
	var logs []LogEntry
	var spans []Span
	var samples []Sample
	for i := range 8000 {
		at := start.Add(time.Duration(i) * 20 * time.Second)
		logs = append(logs, LogEntry{ResourceID: "service:web", Stream: "stdout", Timestamp: at, Message: strings.Repeat("line of output ", 20)})
		id := strings.Repeat("0", 8) + time.Unix(int64(i), 0).UTC().Format("20060102150405")
		spans = append(spans, Span{TraceID: id, SpanID: id, ResourceID: "service:api", Name: "GET /", StartNs: at.UnixNano(), EndNs: at.UnixNano() + 1, Attrs: `{"k":"` + strings.Repeat("v", 200) + `"}`})
		samples = append(samples, Sample{ResourceID: "service:web", Metric: "cpu_percent", Timestamp: at, Value: float64(i)})
	}
	if err := db.WriteLogBatch(ctx, logs); err != nil {
		t.Fatalf("seed logs: %v", err)
	}
	if err := db.WriteSpans(ctx, spans); err != nil {
		t.Fatalf("seed spans: %v", err)
	}
	if err := db.WriteSamples(ctx, samples); err != nil {
		t.Fatalf("seed samples: %v", err)
	}
	return db
}

func rowCounts(t *testing.T, db *DB) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, table := range []string{"log_entries", "spans", "metric_samples", "metric_rollups"} {
		var n int64
		if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		out[table] = n
	}
	return out
}

func liveBytes(t *testing.T, db *DB) int64 {
	t.Helper()
	n, err := db.LiveBytes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestReclaimBudgetEndsUnderBudgetAboveFloors(t *testing.T) {
	db := seedBudgetDB(t)
	ctx := context.Background()
	before := liveBytes(t, db)
	fileBefore, err := db.FileBytes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b := DiskBudget{Bytes: before / 3, Enforce: true, FloorBytes: testFloor}
	m := NewMaintainer(db, 0, 0, nil)
	SetDiskBudgetSource(func(context.Context) DiskBudget { return b })
	t.Cleanup(func() { SetDiskBudgetSource(nil) })
	if err := m.RollupOnce(ctx); err != nil {
		t.Fatal(err)
	}
	sweeps := 0
	for ; sweeps < 8 && liveBytes(t, db) > b.Bytes; sweeps++ {
		if err := m.budgetOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := liveBytes(t, db); got > b.Bytes {
		t.Fatalf("live = %d after %d sweeps, budget %d (was %d)", got, sweeps, b.Bytes, before)
	}
	if after, err := db.FileBytes(ctx); err != nil || after >= fileBefore {
		t.Errorf("file did not shrink: %d -> %d (%v)", fileBefore, after, err)
	}
	u, err := db.DiskUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{SourceLogs, SourceTraces, SourceMetrics} {
		if s := u.Source(name); s.Rows == 0 {
			t.Errorf("source %s was emptied below its floor", name)
		}
	}
}

func TestBudgetOffDeletesNothing(t *testing.T) {
	db := seedBudgetDB(t)
	ctx := context.Background()
	want := rowCounts(t, db)
	live := liveBytes(t, db)
	for name, b := range map[string]DiskBudget{
		"no budget":   {Enforce: true},
		"warn only":   {Bytes: live / 4, FloorBytes: testFloor},
		"under limit": {Bytes: live * 2, Enforce: true},
	} {
		res, err := db.ReclaimBudget(ctx, b)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(res.Deleted) != 0 {
			t.Errorf("%s: deleted %+v", name, res.Deleted)
		}
	}
	plan, _, err := db.PreviewBudget(ctx, DiskBudget{Bytes: live / 4, FloorBytes: testFloor})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Cuts) == 0 || plan.Cuts[0].Source != SourceTraces || plan.Cuts[0].Until.IsZero() ||
		len(plan.Cuts[0].ResourceIDs) != 1 || plan.Cuts[0].ResourceIDs[0] != "service:api" {
		t.Errorf("preview = %+v", plan.Cuts)
	}
	for table, n := range rowCounts(t, db) {
		if n != want[table] {
			t.Errorf("%s rows = %d, want %d", table, n, want[table])
		}
	}
}

func TestReclaimNeverDropsUnrolledRaw(t *testing.T) {
	db := seedBudgetDB(t)
	ctx := context.Background()
	// Roll up only the older half.
	for range 3 {
		if _, err := db.Rollup(ctx, budgetNow.Add(-26*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	done, err := db.rollupWatermark(ctx, tierMinute)
	if err != nil || done == 0 {
		t.Fatalf("watermark = %d, %v", done, err)
	}
	keep := done - cumulativeLookbackSeconds()
	unrolled := func() (n int64) {
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM metric_samples WHERE ts >= ?`, keep).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	want := unrolled()
	for range 4 {
		if _, err := db.ReclaimBudget(ctx, DiskBudget{Bytes: 4096, Enforce: true}); err != nil {
			t.Fatal(err)
		}
	}
	if got := unrolled(); got != want {
		t.Fatalf("unrolled raw rows = %d, want %d", got, want)
	}
	if rowCounts(t, db)["metric_samples"] != want {
		t.Errorf("rolled up raw rows should be gone under a tiny budget")
	}
}

func TestPlanCutsKeepsFloorsAndReportsUnmet(t *testing.T) {
	u := DiskUsage{LiveBytes: 1000, Sources: []SourceUsage{
		{Source: SourceLogs, Bytes: 600, Rows: 60, Cuttable: 60},
		{Source: SourceTraces, Bytes: 300, Rows: 30, Cuttable: 30},
		{Source: SourceDeployLogs, Bytes: 100, Rows: 10},
	}}
	p := PlanCuts(u, DiskBudget{Bytes: 200, FloorBytes: 100}, 100)
	if len(p.Cuts) != 2 || p.Cuts[0].Source != SourceTraces || p.Cuts[0].Rows != 20 || p.Cuts[1].Rows != 50 || p.UnmetBytes != 100 {
		t.Fatalf("plan = %+v", p)
	}
}

func TestDiskUsageSplitsAndForecasts(t *testing.T) {
	db := seedBudgetDB(t)
	ctx := context.Background()
	u, err := db.DiskUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, s := range u.Sources {
		sum += s.Bytes
	}
	if u.Source(SourceLogs).Bytes == 0 || u.Source(SourceTraces).Rows != 8000 || sum < u.LiveBytes*9/10 || sum > u.LiveBytes*11/10 {
		t.Fatalf("usage = %+v", u)
	}
	net, err := db.DailyGrowth(ctx, u, 15*24*time.Hour)
	if err != nil || net[SourceLogs] <= 0 {
		t.Fatalf("growth = %v, %v", net, err)
	}
}

func TestConcurrentReclaimsKeepFloors(t *testing.T) {
	db := seedBudgetDB(t)
	// A target no pass can reach, so both runs push every source against its floor.
	b := DiskBudget{Bytes: 1, Enforce: true, FloorBytes: testFloor}
	single, err := db.DiskUsage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	plan := PlanCuts(single, b, currentCapTargetPercent())
	want := rowCounts(t, db)
	tables := map[string]string{SourceLogs: "log_entries", SourceTraces: "spans"}
	for _, c := range plan.Cuts {
		if table, ok := tables[c.Source]; ok {
			want[table] -= c.Rows
		}
	}
	db.budgetMu.Lock()
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := db.ReclaimBudget(context.Background(), b)
			errs <- err
		}()
	}
	select {
	case err := <-errs:
		t.Fatalf("reclaim ran beside another pass: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	db.budgetMu.Unlock()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	got := rowCounts(t, db)
	for _, table := range tables {
		// The second pass replans from the trimmed usage, so it can take only estimate drift.
		if got[table] < want[table]/2 || got[table] == 0 {
			t.Errorf("%s = %d rows, one pass leaves %d", table, got[table], want[table])
		}
	}
}

func TestShareBytesDoesNotOverflow(t *testing.T) {
	const huge = int64(1) << 50
	if got := shareBytes(huge, huge/2, huge); got != huge/2 {
		t.Fatalf("shareBytes = %d, want %d", got, huge/2)
	}
}

func TestDeleteOldestStopsAtBatchWhenTimestampsTie(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	at := budgetNow.Add(-time.Hour)
	var samples []Sample
	for i := range 1000 {
		samples = append(samples, Sample{ResourceID: "service:web", Metric: "m" + strconv.Itoa(i), Timestamp: at, Value: 1})
	}
	if err := db.WriteSamples(ctx, samples); err != nil {
		t.Fatalf("seed samples: %v", err)
	}
	var table budgetTable
	for _, bt := range budgetTables {
		if bt.table == "metric_samples" {
			table = bt
		}
	}
	// The kept 900 rows stand in for a source floor: a tied boundary used to delete all 1000.
	n, err := db.deleteOldest(ctx, table, math.MaxInt64, 100)
	if err != nil {
		t.Fatal(err)
	}
	if left := rowCounts(t, db)["metric_samples"]; n != 100 || left != 900 {
		t.Fatalf("deleted %d, left %d; want 100 and 900", n, left)
	}
}
