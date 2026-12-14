package reconcile

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"
)

// Lanes records which remote node each controller works on, so one node's
// controllers run apart from everyone else's.
type Lanes struct {
	mu   sync.RWMutex
	byID map[string]string
}

// NewLanes returns an empty assignment: every controller stays on the main path.
func NewLanes() *Lanes { return &Lanes{byID: map[string]string{}} }

// Set puts the controller name on lane; an empty lane takes it off.
func (l *Lanes) Set(name, lane string) {
	// ref: f59461b1b378
	l.mu.Lock()
	defer l.mu.Unlock()
	if lane == "" {
		delete(l.byID, name)
		return
	}
	l.byID[name] = lane
}

// Of returns name's lane, empty for none.
func (l *Lanes) Of(name string) string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.byID[name]
}

// SetLanes gives every lane its own single worker for keyed controllers, at
// any worker count. Call it before Run.
func (e *Engine) SetLanes(l *Lanes) { e.lanes = l }

func (e *Engine) laneOf(name string) string {
	if e.lanes == nil || e.keyed == nil || !e.keyed(name) {
		return ""
	}
	return e.lanes.Of(name)
}

// queueFor picks name's queue. A run still in flight keeps its old queue, so
// a moved resource never reconciles twice at once.
func (e *Engine) queueFor(ctx context.Context, name string) *keyQueue {
	lane := e.laneOf(name)
	var q *keyQueue
	if lane == "" {
		if e.concurrent(name) {
			q = e.keyQueueFor(ctx)
		}
	} else {
		e.qmu.Lock()
		if q = e.laneQueues[lane]; q == nil {
			if e.laneQueues == nil {
				e.laneQueues = map[string]*keyQueue{}
			}
			q = newKeyQueue(ctx, 1, e.laneTimeout(), e.reconcileKeyed)
			q.slowFn = e.isSlow
			e.laneQueues[lane] = q
		}
		e.qmu.Unlock()
	}
	if old := e.busyElsewhere(name, q); old != nil {
		return old
	}
	return q
}

// laneTimeout keeps the sequential contract at one worker: no per key cut, so
// a Create or pull is never redone while the agent still runs it.
func (e *Engine) laneTimeout() time.Duration {
	if e.workers > 1 {
		return e.keyTimeout
	}
	return 0
}

func (e *Engine) queues() []*keyQueue {
	e.qmu.Lock()
	defer e.qmu.Unlock()
	out := slices.Collect(maps.Values(e.laneQueues))
	if e.queue != nil {
		out = append(out, e.queue)
	}
	return out
}

// busyElsewhere returns a queue other than q that is running name, dropping
// name's waiting entry from the idle ones.
func (e *Engine) busyElsewhere(name string, q *keyQueue) *keyQueue {
	if e.lanes == nil {
		return nil
	}
	var busy *keyQueue
	for _, other := range e.queues() {
		if other != q && other.release(name) {
			busy = other
		}
	}
	return busy
}

// release reports whether name is in flight here, and otherwise forgets it.
func (q *keyQueue) release(name string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.inflight[name]; ok {
		return true
	}
	delete(q.latest, name)
	if _, ok := q.pending[name]; ok {
		delete(q.pending, name)
		q.order = slices.DeleteFunc(q.order, func(n string) bool { return n == name })
	}
	return false
}

// retain forgets controllers absent from live and returns the lanes still used.
func (l *Lanes) retain(live map[string]struct{}) map[string]struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	used := map[string]struct{}{}
	for name, lane := range l.byID {
		if _, ok := live[name]; !ok {
			delete(l.byID, name)
			continue
		}
		used[lane] = struct{}{}
	}
	return used
}

// retainLanes closes idle lane queues no live controller uses, so a removed
// node leaves no worker or map entry behind.
func (e *Engine) retainLanes(live map[string]struct{}) {
	if e.lanes == nil {
		return
	}
	used := e.lanes.retain(live)
	var idle []*keyQueue
	e.qmu.Lock()
	for lane, q := range e.laneQueues {
		if _, ok := used[lane]; !ok && q.idle() {
			delete(e.laneQueues, lane)
			idle = append(idle, q)
		}
	}
	e.qmu.Unlock()
	for _, q := range idle {
		q.close(0)
	}
}

func (q *keyQueue) idle() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.order) == 0 && len(q.inflight) == 0
}

// laneStats folds every lane into s, so the health page counts work held on lanes too.
func (e *Engine) laneStats(s *QueueStats, now time.Time) {
	for _, q := range e.laneQueues {
		ls := q.stats(now)
		s.Lanes++
		s.Workers += ls.Workers
		s.Depth += ls.Depth
		s.InFlight += ls.InFlight
		s.OldestWait = max(s.OldestWait, ls.OldestWait)
		s.Kinds = mergeKinds(s.Kinds, ls.Kinds)
	}
}
