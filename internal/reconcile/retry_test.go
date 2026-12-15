package reconcile

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/metrics"
)

func TestRetryBudgetParksAndReportsPerKind(t *testing.T) {
	e := NewEngine(testLogger())
	e.jitter = func(int64) int64 { return 0 }
	e.SetRetryPolicySource(func() RetryPolicy {
		return RetryPolicy{Max: 3, Base: time.Millisecond, Cap: 4 * time.Millisecond, PerMinute: 100}
	})
	name := "app/web"
	for range 6 {
		e.retry.observe(name, 20*time.Millisecond, true)
		e.scheduleRequeue(name, time.Second)
	}
	rows := e.kindRows()
	if len(rows) != 1 || rows[0].Kind != "app" {
		t.Fatalf("rows = %+v", rows)
	}
	r := rows[0]
	if r.Retries != 3 || r.Dropped != 1 || r.Parked != 1 || r.DurationCount != 6 {
		t.Fatalf("retries=%d dropped=%d parked=%d runs=%d", r.Retries, r.Dropped, r.Parked, r.DurationCount)
	}
	d, ok, _ := e.retry.admit(name, time.Now())
	if ok || d != 0 {
		t.Fatalf("parked name must not be admitted")
	}

	e.retry.unparkAll()
	e.retry.observe(name, time.Millisecond, false)
	if rows = e.kindRows(); rows[0].Parked != 0 {
		t.Fatalf("parked after resync and success = %d", rows[0].Parked)
	}

	var b bytes.Buffer
	mk := metrics.ReconcileKind{Kind: r.Kind, Retries: r.Retries, Dropped: r.Dropped, Parked: r.Parked,
		DurationBounds: DurationBounds, DurationCounts: r.DurationCounts, DurationCount: r.DurationCount, DurationSum: r.DurationSum}
	if err := metrics.WriteReconcileQueue(&b, "lr_", metrics.ReconcileQueue{Depth: 2, Kinds: []metrics.ReconcileKind{mk}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`lr_reconcile_queue_kind_retries_total{kind="app"} 3`,
		`lr_reconcile_queue_kind_parked{kind="app"} 1`,
		`lr_reconcile_duration_seconds_count{kind="app"} 6`,
	} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("missing %q", want)
		}
	}
}
