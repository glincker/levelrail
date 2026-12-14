package reconcile

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

type measuredApp struct {
	name  string
	fail  bool
	work  time.Duration
	runs  atomic.Int64
	after time.Duration
}

func (m *measuredApp) Name() string { return m.name }
func (m *measuredApp) Reconcile(context.Context) (Result, error) {
	m.runs.Add(1)
	time.Sleep(m.work)
	if m.fail {
		return Result{RequeueAfter: m.after}, errors.New("always failing")
	}
	return Result{}, nil
}

// TestBackpressureMeasure prints goroutines, wakeups per second and the oldest
// wait with 200 controllers of which 20 always fail; it asserts only sanity.
func TestBackpressureMeasure(t *testing.T) {
	t.Setenv(EnvRequeueMax, "100ms")
	apps := make([]*measuredApp, 200)
	for i := range apps {
		apps[i] = &measuredApp{name: fmt.Sprintf("app/c%03d", i), fail: i < 20, work: 2 * time.Millisecond, after: 5 * time.Millisecond}
	}
	e := NewEngine(testLogger())
	e.SetWorkers(4, time.Hour)
	e.SetKeyed(isApp)
	e.SetSource(func(context.Context) ([]Controller, error) {
		out := make([]Controller, len(apps))
		for i, a := range apps {
			out[i] = a
		}
		return out, nil
	})
	runEngine(t, e)

	const window = 2 * time.Second
	var peakG int
	var maxWait time.Duration
	end := time.Now().Add(window)
	for time.Now().Before(end) {
		peakG = max(peakG, runtime.NumGoroutine())
		if q := e.Stats().Queue; q != nil {
			maxWait = max(maxWait, q.OldestWait)
		}
		time.Sleep(10 * time.Millisecond)
	}
	var failRuns int64
	for _, a := range apps[:20] {
		failRuns += a.runs.Load()
	}
	t.Logf("MEASURE goroutines_peak=%d failing_wakeups_per_sec=%.0f oldest_wait_ms=%d", peakG, float64(failRuns)/window.Seconds(), maxWait.Milliseconds())
	if failRuns == 0 {
		t.Error("failing controllers never ran")
	}
}

func TestJitteredStaysInUpperHalf(t *testing.T) {
	e := NewEngine(testLogger())
	e.jitter = func(n int64) int64 { return n - 1 }
	if got := e.jittered(100 * time.Millisecond); got != 100*time.Millisecond {
		t.Errorf("max jitter = %v, want the full delay", got)
	}
	e.jitter = func(int64) int64 { return 0 }
	if got := e.jittered(100 * time.Millisecond); got != 50*time.Millisecond {
		t.Errorf("min jitter = %v, want half the delay", got)
	}
}

func TestRetryBudgetSlowPathAndKindCap(t *testing.T) {
	e := NewEngine(testLogger())
	e.SetRetryBudgetSource(func() int { return 3 })
	for range 3 {
		e.recordOutcome("app/x", true)
	}
	if !e.isSlow("app/x") {
		t.Fatal("controller past its retry budget is not on the slow path")
	}
	e.recordOutcome("app/x", false)
	if e.isSlow("app/x") {
		t.Error("one success must clear the slow path")
	}

	q := newKeyQueue(context.Background(), 0, 0, func(context.Context, Controller) {})
	defer q.close(0)
	q.capFn = func() int { return 1 }
	q.slowFn = func(name string) bool { return name == "app/slow" }
	now := time.Now()
	for _, n := range []string{"app/slow", "app/a", "db/b"} {
		q.add(&measuredApp{name: n}, now)
	}
	q.mu.Lock()
	q.inflight["app/busy"] = func() {}
	i := q.pickLocked()
	got := q.order[i]
	q.mu.Unlock()
	if got != "db/b" {
		t.Errorf("picked %q, want db/b: app is at its cap and app/slow yields", got)
	}
	if st := q.stats(now); len(st.Kinds) != 2 || st.Kinds[0].Kind != "app" || st.Kinds[0].InFlight != 1 {
		t.Errorf("kinds = %+v", st.Kinds)
	}
}
