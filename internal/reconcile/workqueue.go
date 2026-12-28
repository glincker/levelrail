package reconcile

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// EnvWorkers is how many keyed controllers may reconcile at once. 1 keeps the
// sequential pass exactly as it was; 4 or 8 is recommended for many apps.
const EnvWorkers = "APP_RECONCILE_WORKERS"

// EnvKeyTimeout bounds one keyed reconcile when EnvWorkers is above 1.
const EnvKeyTimeout = "APP_RECONCILE_KEY_TIMEOUT"

const (
	defaultWorkers       = 1
	maxWorkers           = 64
	defaultKeyTimeout    = 10 * time.Minute
	defaultStatusTimeout = 5 * time.Second
	minStatusTimeout     = time.Second
	maxStatusTimeout     = time.Minute
)

// WorkersFromEnv reads EnvWorkers; invalid or below 1 means 1.
func WorkersFromEnv(getenv func(string) string) int {
	if getenv == nil {
		getenv = os.Getenv
	}
	n, err := strconv.Atoi(getenv(EnvWorkers))
	if err != nil || n < 1 {
		return defaultWorkers
	}
	return min(n, maxWorkers)
}

// KeyTimeoutFromEnv reads EnvKeyTimeout; invalid or non-positive means the default.
func KeyTimeoutFromEnv(getenv func(string) string) time.Duration {
	if getenv == nil {
		getenv = os.Getenv
	}
	if d, err := time.ParseDuration(getenv(EnvKeyTimeout)); err == nil && d > 0 {
		return d
	}
	return defaultKeyTimeout
}

// SetStatusTimeoutSource makes every status write re-read its bound, so the
// reconcile.status_timeout runtime setting applies live. Call it before Run.
func (e *Engine) SetStatusTimeoutSource(f func() time.Duration) { e.statusTimeoutSource = f }

// statusWriteTimeout clamps the live value because env seeds are only parsed,
// not range checked, and a zero bound would drop every failure condition.
func (e *Engine) statusWriteTimeout() time.Duration {
	if e.statusTimeoutSource == nil {
		return defaultStatusTimeout
	}
	d := e.statusTimeoutSource()
	if d <= 0 {
		return defaultStatusTimeout
	}
	return min(max(d, minStatusTimeout), maxStatusTimeout)
}

type queued struct {
	c     Controller
	since time.Time
}

// keyQueue runs controllers on a bounded pool with at most one in flight per
// name. A name added again while queued keeps its place and takes the newer
// controller; added while in flight, it runs once more after the current run.
type keyQueue struct {
	mu       sync.Mutex
	cond     *sync.Cond
	pending  map[string]queued
	latest   map[string]Controller // newest instance added per name, for timer requeues
	order    []string
	inflight map[string]context.CancelFunc
	live     map[string]struct{} // names the last pass saw; nil until the first retain
	closed   bool
	alive    int
	target   int

	// capFn and slowFn are optional: nil means no per-kind cap and no slow path.
	capFn  func() int
	slowFn func(name string) bool

	base    context.Context
	cancel  context.CancelFunc
	timeout time.Duration
	run     func(ctx context.Context, c Controller)
	wg      sync.WaitGroup
}

func newKeyQueue(parent context.Context, workers int, timeout time.Duration, run func(context.Context, Controller)) *keyQueue {
	base, cancel := context.WithCancel(context.WithoutCancel(parent))
	q := &keyQueue{
		pending:  map[string]queued{},
		latest:   map[string]Controller{},
		inflight: map[string]context.CancelFunc{},
		base:     base,
		cancel:   cancel,
		timeout:  timeout,
		run:      run,
	}
	q.cond = sync.NewCond(&q.mu)
	q.alive, q.target = workers, workers
	q.wg.Add(workers)
	for range workers {
		go q.worker()
	}
	return q
}

func (q *keyQueue) add(c Controller, now time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.addLocked(c, now)
}

func (q *keyQueue) addLocked(c Controller, now time.Time) {
	name := c.Name()
	if q.closed {
		return
	}
	q.latest[name] = c
	if p, ok := q.pending[name]; ok {
		q.pending[name] = queued{c: c, since: p.since}
		return
	}
	q.pending[name] = queued{c: c, since: now}
	q.order = append(q.order, name)
	q.cond.Signal()
}

// requeue is add for a run asking to be looked at again, using the newest
// instance for name, skipped once the name has left the live set. One lock
// hold, so a name released to another lane in between is never re-added here.
func (q *keyQueue) requeue(name string, now time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	_, known := q.live[name]
	gone := q.live != nil && !known
	if c := q.latest[name]; !gone && c != nil {
		q.addLocked(c, now)
	}
}

// retain drops queued names absent from live and cancels their in-flight run,
// so a deleted app never keeps converging after its desired state is gone.
func (q *keyQueue) retain(live map[string]struct{}) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.live = live
	kept := q.order[:0]
	for _, name := range q.order {
		if _, ok := live[name]; ok {
			kept = append(kept, name)
			continue
		}
		delete(q.pending, name)
	}
	q.order = kept
	for name := range q.latest {
		if _, ok := live[name]; !ok {
			delete(q.latest, name)
		}
	}
	for name, cancel := range q.inflight {
		if _, ok := live[name]; !ok {
			cancel()
		}
	}
}

// next blocks until a runnable name is queued, FIFO by first add. A name is not
// runnable while in flight or while its kind holds its cap of workers; names on
// the slow path go only when no healthy name can.
func (q *keyQueue) next() (string, Controller, context.Context, context.CancelFunc, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for {
		if q.closed {
			q.alive--
			return "", nil, nil, nil, false
		}
		if q.alive > q.target {
			q.alive--
			return "", nil, nil, nil, false
		}
		if i := q.pickLocked(); i >= 0 {
			name := q.order[i]
			c := q.pending[name].c
			delete(q.pending, name)
			q.order = append(q.order[:i], q.order[i+1:]...)
			ctx, cancel := context.WithCancel(q.base)
			if q.timeout > 0 {
				cancel()
				ctx, cancel = NewRunContext(q.base, q.timeout)
			}
			q.inflight[name] = cancel
			return name, c, ctx, cancel, true
		}
		q.cond.Wait()
	}
}

func (q *keyQueue) pickLocked() int {
	limit := 0
	if q.capFn != nil {
		limit = q.capFn()
	}
	var held map[string]int
	if limit > 0 {
		held = map[string]int{}
		for name := range q.inflight {
			held[kindOfName(name)]++
		}
	}
	slowAt := -1
	for i, name := range q.order {
		if _, busy := q.inflight[name]; busy {
			continue
		}
		if limit > 0 && held[kindOfName(name)] >= limit {
			continue
		}
		if q.slowFn != nil && q.slowFn(name) {
			if slowAt < 0 {
				slowAt = i
			}
			continue
		}
		return i
	}
	return slowAt
}

// resize changes the pool size live: growing starts workers, shrinking lets
// idle or finishing workers retire.
func (q *keyQueue) resize(n int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || n < 1 || n == q.target {
		return
	}
	q.target = n
	for q.alive < q.target {
		q.alive++
		q.wg.Add(1)
		go q.worker()
	}
	q.cond.Broadcast()
}

func (q *keyQueue) worker() {
	defer q.wg.Done()
	for {
		name, c, ctx, cancel, ok := q.next()
		if !ok {
			return
		}
		q.run(ctx, c)
		cancel()
		q.mu.Lock()
		delete(q.inflight, name)
		q.mu.Unlock()
		// A name skipped while in flight may now be runnable by any worker.
		q.cond.Broadcast()
	}
}

// close stops taking work, lets in-flight runs finish for at most drain, then
// cancels them and waits for every worker to exit.
func (q *keyQueue) close(drain time.Duration) {
	q.mu.Lock()
	q.closed = true
	q.pending = map[string]queued{}
	q.order = nil
	q.cond.Broadcast()
	q.mu.Unlock()
	if drain <= 0 {
		q.cancel()
	}
	done := make(chan struct{})
	go func() { q.wg.Wait(); close(done) }()
	if drain > 0 {
		t := time.NewTimer(drain)
		defer t.Stop()
		select {
		case <-done:
		case <-t.C:
			q.cancel()
		}
	}
	<-done
	q.cancel()
}

// QueueStats is the keyed pool's state for the control plane health page.
type QueueStats struct {
	Workers    int           `json:"workers"`
	Depth      int           `json:"queue_depth"`
	InFlight   int           `json:"in_flight"`
	OldestWait time.Duration `json:"oldest_wait_ns"`
	Lanes      int           `json:"lanes,omitempty"`
	// Kinds, SlowPath and ShedTotal show where a backlog sits and how much work is held back.
	Kinds     []KindStats `json:"kinds"`
	SlowPath  int         `json:"slow_path"`
	ShedTotal int64       `json:"shed_total"`
}

func (q *keyQueue) stats(now time.Time) QueueStats {
	q.mu.Lock()
	defer q.mu.Unlock()
	s := QueueStats{Workers: q.alive, Depth: len(q.order), InFlight: len(q.inflight)}
	kinds := map[string]*KindStats{}
	row := func(name string) *KindStats {
		k := kindOfName(name)
		if kinds[k] == nil {
			kinds[k] = &KindStats{Kind: k}
		}
		return kinds[k]
	}
	for name, p := range q.pending {
		w := now.Sub(p.since)
		s.OldestWait = max(s.OldestWait, w)
		r := row(name)
		r.Depth++
		r.OldestWait = max(r.OldestWait, w)
	}
	for name := range q.inflight {
		row(name).InFlight++
	}
	s.Kinds = make([]KindStats, 0, len(kinds))
	for _, r := range kinds {
		s.Kinds = append(s.Kinds, *r)
	}
	slices.SortFunc(s.Kinds, func(a, b KindStats) int { return strings.Compare(a.Kind, b.Kind) })
	return s
}
