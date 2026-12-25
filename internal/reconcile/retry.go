package reconcile

import (
	"sync"
	"time"
)

// DurationBounds are the upper bounds in seconds of the per-kind reconcile
// duration histogram; the last bucket is implicit (+Inf).
var DurationBounds = []float64{0.01, 0.05, 0.25, 1, 5, 30, 120}

// RetryPolicy is the live retry tuning; a zero Max or Base disables the policy
// so the older requeue behavior stays as it was.
type RetryPolicy struct {
	Max       int
	Base, Cap time.Duration
	PerMinute int
}

// SetRetryPolicySource makes every failed requeue re-read its backoff, retry
// limit and per-kind rate budget, so the reconcile.retry_* settings apply live.
func (e *Engine) SetRetryPolicySource(f func() RetryPolicy) { e.retry.policy = f }

type kindRetry struct {
	retries, dropped int64
	window           []time.Time
	buckets          []int64
	count            int64
	sum              float64
}

// retryLedger holds per-kind queue counters and the names parked after their
// retries ran out. Labels stay on kind only, a bounded set.
type retryLedger struct {
	policy func() RetryPolicy
	mu     sync.Mutex
	kinds  map[string]*kindRetry
	streak map[string]int
	parked map[string]struct{}
}

func (l *retryLedger) kindLocked(kind string) *kindRetry {
	// ref: 71f4dc5e5fef
	if l.kinds == nil {
		l.kinds = map[string]*kindRetry{}
		l.streak = map[string]int{}
		l.parked = map[string]struct{}{}
	}
	k := l.kinds[kind]
	if k == nil {
		k = &kindRetry{buckets: make([]int64, len(DurationBounds)+1)}
		l.kinds[kind] = k
	}
	return k
}

// observe records one finished run: its duration and whether it failed.
func (l *retryLedger) observe(name string, d time.Duration, failed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := l.kindLocked(kindOfName(name))
	s := d.Seconds()
	i := 0
	for i < len(DurationBounds) && s > DurationBounds[i] {
		i++
	}
	k.buckets[i]++
	k.count++
	k.sum += s
	if failed {
		l.streak[name]++
		return
	}
	delete(l.streak, name)
	delete(l.parked, name)
}

// admit decides whether a failed name may be retried now and after how long.
// It parks the name when its retries or its kind's per-minute budget run out.
func (l *retryLedger) admit(name string, now time.Time) (delay time.Duration, ok, active bool) {
	if l.policy == nil {
		return 0, true, false
	}
	p := l.policy()
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.streak[name]
	if p.Max <= 0 || p.Base <= 0 || n == 0 {
		return 0, true, false
	}
	k := l.kindLocked(kindOfName(name))
	if _, held := l.parked[name]; held {
		return 0, false, true
	}
	cut := now.Add(-time.Minute)
	kept := k.window[:0]
	for _, t := range k.window {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	k.window = kept
	if n > p.Max || (p.PerMinute > 0 && len(k.window) >= p.PerMinute) {
		l.parked[name] = struct{}{}
		k.dropped++
		return 0, false, true
	}
	k.window = append(k.window, now)
	k.retries++
	delay = p.Base
	for i := 1; i < n && delay < p.Cap; i++ {
		delay *= 2
	}
	if p.Cap > 0 && delay > p.Cap {
		delay = p.Cap
	}
	return delay, true, true
}

// unparkAll lets every parked name run again; called at the full resync.
func (l *retryLedger) unparkAll() {
	l.mu.Lock()
	clear(l.parked)
	l.mu.Unlock()
}

// reset clears one name's failure streak and unparks it.
func (l *retryLedger) reset(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.streak, name)
	delete(l.parked, name)
}

// forget drops names that left the live set.
func (l *retryLedger) forget(live map[string]struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for name := range l.streak {
		if _, ok := live[name]; !ok {
			delete(l.streak, name)
			delete(l.parked, name)
		}
	}
}

// fill adds retry counters and the duration histogram to rows by kind,
// creating a row for a kind the queue does not show right now.
func (l *retryLedger) fill(rows []KindStats) []KindStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	parked := map[string]int{}
	for name := range l.parked {
		parked[kindOfName(name)]++
	}
	idx := map[string]int{}
	for i, r := range rows {
		idx[r.Kind] = i
	}
	for kind, k := range l.kinds {
		i, ok := idx[kind]
		if !ok {
			rows = append(rows, KindStats{Kind: kind})
			i = len(rows) - 1
		}
		r := &rows[i]
		r.Retries, r.Dropped, r.Parked = k.retries, k.dropped, parked[kind]
		r.DurationCounts = append([]int64(nil), k.buckets...)
		r.DurationCount, r.DurationSum = k.count, k.sum
	}
	return rows
}

// kindRows is the retry view alone, for callers without queue rows.
func (e *Engine) kindRows() []KindStats { return e.retry.fill(nil) }
