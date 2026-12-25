package functions

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// lanes counts the calls in flight per function, so one hung function cannot take every worker.
type lanes struct {
	mu     sync.Mutex
	busy   map[string]int
	total  int
	last   string
	late   map[string]int
	probes map[string]time.Time
	since  map[string]time.Time
	wg     sync.WaitGroup
}

func (l *lanes) take(name string, perFunction, workers int) bool {
	// ref: a5f1e7879490
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy == nil {
		l.busy = map[string]int{}
	}
	if l.total >= workers || l.busy[name] >= perFunction {
		return false
	}
	l.busy[name]++
	l.total++
	return true
}

func (l *lanes) release(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[name]--; l.busy[name] <= 0 {
		delete(l.busy, name)
	}
	l.total--
}

// paused reports a function held for repeated timeouts, when it is tried next and since when.
func (l *lanes) paused(name string, after int) (next, since time.Time, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.late[name] < max(after, 1) {
		return time.Time{}, time.Time{}, false
	}
	return l.probes[name], l.since[name], true
}

func (l *lanes) result(name string, timedOut bool, now, next time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !timedOut {
		delete(l.late, name)
		delete(l.probes, name)
		delete(l.since, name)
		return
	}
	if l.late == nil {
		l.late, l.probes, l.since = map[string]int{}, map[string]time.Time{}, map[string]time.Time{}
	}
	if l.late[name] == 0 {
		l.since[name] = now
	}
	l.late[name]++
	l.probes[name] = next
}

func (l *lanes) probeAt(name string, next time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.probes != nil {
		l.probes[name] = next
	}
}

// Resume forgets name's timeouts so its calls are sent again at once.
func (q *Queue) Resume(name string) {
	q.lanes.result(name, false, time.Time{}, time.Time{})
	q.Kick()
}

// dispatch starts senders for due calls and returns without waiting; trim also gives up calls held too
// long. Only one goroutine may call it at a time.
func (q *Queue) dispatch(ctx context.Context, trim bool) {
	names, err := q.Store.ListDueFunctions(ctx, q.now())
	if err != nil {
		if ctx.Err() == nil {
			q.Logger.Error("functions: list due functions failed", slog.String("error", err.Error()))
		}
		return
	}
	policy := q.CurrentPolicy(ctx)
	workers := max(q.Config.Workers, 1)
	// One worker always stays free for the other functions.
	perFunction := min(max(policy.PerFunction, 1), max(workers-1, 1))
	// Start after the function served last, so none waits for ever when all workers are taken.
	start, found := slices.BinarySearch(names, q.lanes.last)
	if found {
		start++
	}
	for i := range names {
		if ctx.Err() != nil {
			return
		}
		q.serve(ctx, names[(start+i)%len(names)], policy, perFunction, workers, trim)
	}
}

func (q *Queue) serve(ctx context.Context, name string, policy QueuePolicy, perFunction, workers int, trim bool) {
	state, err := q.State(ctx, name)
	if err != nil {
		if ctx.Err() == nil {
			q.Logger.Warn("functions: check function failed", slog.String("function", name), slog.String("error", err.Error()))
		}
		return
	}
	probe := false
	switch {
	case state.Gone:
		if _, err := q.Store.GiveUpFunctionQueue(ctx, name, noteDeleted, q.now()); err != nil {
			q.Logger.Warn("functions: give up calls of a deleted function failed", slog.String("function", name), slog.String("error", err.Error()))
		}
		return
	case state.Hold == HoldTimeouts && !q.now().Before(state.ProbeAt):
		probe, perFunction = true, 1
	case state.Hold != "":
		if trim && q.trims(state, policy) {
			q.trimHeld(ctx, name, state.Hold)
		}
		return
	}
	for q.lanes.take(name, perFunction, workers) {
		inv, ok, err := q.Store.ClaimFunctionInvocationFor(ctx, name, q.now())
		if err != nil || !ok {
			q.lanes.release(name)
			if err != nil && ctx.Err() == nil {
				q.Logger.Error("functions: claim invocation failed", slog.String("error", err.Error()))
			}
			return
		}
		q.lanes.last = name
		if probe {
			q.lanes.probeAt(name, q.now().Add(policy.ProbeInterval))
		}
		q.lanes.wg.Add(1)
		go func() {
			defer q.lanes.wg.Done()
			sent := q.deliver(ctx, inv)
			q.lanes.release(name)
			// A returned call is due at once; waking for it would spin.
			if sent {
				q.Kick()
			}
		}()
	}
}
