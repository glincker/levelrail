package reconcile

import (
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// pressureState tracks consecutive failures per controller so a persistently
// failing one drops to a slow path instead of competing with healthy keys.
type pressureState struct {
	mu    sync.Mutex
	fails map[string]int
	slow  map[string]struct{}
	shed  atomic.Int64
}

// SetRequeueMaxSource makes every requeue re-read its backoff cap, so the
// reconcile.requeue_max runtime setting applies live. Call it before Run.
func (e *Engine) SetRequeueMaxSource(f func() time.Duration) { e.requeueMaxSource = f }

// SetWorkersSource seeds the pool size from the runtime setting and lets later
// changes resize the pool live. Moving between 1 and more than 1 needs a restart.
func (e *Engine) SetWorkersSource(f func() int) {
	// ref: a443a7d49503
	e.workersSource = f
	if f != nil {
		if n := f(); n >= 1 {
			e.workers = min(n, maxWorkers)
		}
	}
}

// SetKindCapSource bounds how many workers one controller kind may hold; 0 or
// less means no cap. Call it before Run.
func (e *Engine) SetKindCapSource(f func() int) { e.kindCapSource = f }

// SetRetryBudgetSource sets how many failures in a row move a controller to the
// slow path; 0 or less disables it. Call it before Run.
func (e *Engine) SetRetryBudgetSource(f func() int) { e.retryBudgetSource = f }

func (e *Engine) requeueLimit() time.Duration {
	if e.requeueMaxSource != nil {
		if d := e.requeueMaxSource(); d > 0 {
			return d
		}
	}
	if d, err := time.ParseDuration(os.Getenv(EnvRequeueMax)); err == nil && d > 0 {
		return d
	}
	return defaultRequeueMax
}

// workerTarget is the live pool size; a pool started with several workers never
// shrinks below two, so the sequential mode is not entered mid-run.
func (e *Engine) workerTarget() int {
	if e.workersSource == nil || e.workers <= 1 {
		return e.workers
	}
	return max(2, min(e.workersSource(), maxWorkers))
}

func (e *Engine) kindCap() int {
	if e.kindCapSource == nil {
		return 0
	}
	return e.kindCapSource()
}

// kindOfName is the controller kind: the part of the name before the first slash.
func kindOfName(name string) string {
	if kind, _, ok := strings.Cut(name, "/"); ok {
		return kind
	}
	return name
}

// jittered spreads d over [d/2, d] so controllers failing together do not wake together.
func (e *Engine) jittered(d time.Duration) time.Duration {
	half := d / 2
	if half <= 0 {
		return d
	}
	pick := e.jitter
	if pick == nil {
		// Retry spread only, not a secret.
		pick = rand.Int64N //nolint:gosec,forbidigo // jitter only
	}
	return half + time.Duration(pick(int64(half)+1))
}

// recordOutcome counts a run's result against the retry budget.
func (e *Engine) recordOutcome(name string, failed bool) {
	budget := 0
	if e.retryBudgetSource != nil {
		budget = e.retryBudgetSource()
	}
	p := &e.pressure
	p.mu.Lock()
	defer p.mu.Unlock()
	if !failed || budget <= 0 {
		delete(p.fails, name)
		delete(p.slow, name)
		return
	}
	if p.fails == nil {
		p.fails = map[string]int{}
		p.slow = map[string]struct{}{}
	}
	p.fails[name]++
	if p.fails[name] >= budget {
		p.slow[name] = struct{}{}
	}
}

func (e *Engine) isSlow(name string) bool {
	p := &e.pressure
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.slow[name]
	return ok
}

// retainPressure forgets controllers that left the live set.
func (e *Engine) retainPressure(live map[string]struct{}) {
	p := &e.pressure
	p.mu.Lock()
	defer p.mu.Unlock()
	for name := range p.fails {
		if _, ok := live[name]; !ok {
			delete(p.fails, name)
			delete(p.slow, name)
		}
	}
	e.retry.forget(live)
}

func (e *Engine) pressureCounts() (slow int, shed int64) {
	p := &e.pressure
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.slow), p.shed.Load()
}

// KindStats is one controller kind's share of the queue.
type KindStats struct {
	Kind       string        `json:"kind"`
	Depth      int           `json:"depth"`
	InFlight   int           `json:"in_flight"`
	OldestWait time.Duration `json:"oldest_wait_ns"`
	// Retries, Dropped and Parked show the retry budget at work; the duration
	// fields are a histogram over DurationBounds with one extra +Inf slot.
	Retries        int64   `json:"retries,omitempty"`
	Dropped        int64   `json:"dropped,omitempty"`
	Parked         int     `json:"parked,omitempty"`
	DurationCounts []int64 `json:"duration_counts,omitempty"`
	DurationCount  int64   `json:"duration_count,omitempty"`
	DurationSum    float64 `json:"duration_sum_seconds,omitempty"`
}

// mergeKinds folds src into dst by kind.
func mergeKinds(dst, src []KindStats) []KindStats {
	for _, k := range src {
		found := false
		for i := range dst {
			if dst[i].Kind == k.Kind {
				dst[i].Depth += k.Depth
				dst[i].InFlight += k.InFlight
				dst[i].OldestWait = max(dst[i].OldestWait, k.OldestWait)
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, k)
		}
	}
	return dst
}
