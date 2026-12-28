package reconcile

import (
	"context"
	"sync"
	"time"
)

type runContextKey struct{}

// runContext is a context whose deadline a long, uninterruptible step can push back. Ending the
// parent still ends it, so a shutdown or a deleted app is never held up.
type runContext struct {
	context.Context
	grace time.Duration
	done  chan struct{}

	mu       sync.Mutex
	err      error
	deadline time.Time
	timer    *time.Timer
}

// NewRunContext is context.WithTimeout with a deadline that ExtendRun can move.
func NewRunContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	// ref: f2376fbe9a64
	rc := &runContext{Context: parent, grace: timeout, done: make(chan struct{}), deadline: time.Now().Add(timeout)}
	rc.mu.Lock()
	rc.timer = time.AfterFunc(timeout, rc.expire)
	rc.mu.Unlock()
	stop := context.AfterFunc(parent, func() { rc.end(parent.Err()) })
	return rc, func() {
		stop()
		rc.end(context.Canceled)
	}
}

// ExtendRun gives every run context around ctx at least d more, plus its own full timeout for the
// steps that follow. A context without one is left as it is.
func ExtendRun(ctx context.Context, d time.Duration) {
	for {
		rc, ok := ctx.Value(runContextKey{}).(*runContext)
		if !ok {
			return
		}
		rc.extend(d)
		ctx = rc.Context
	}
}

func (rc *runContext) extend(d time.Duration) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	until := time.Now().Add(d + rc.grace)
	if rc.err != nil || !until.After(rc.deadline) {
		return
	}
	rc.deadline = until
	rc.timer.Reset(time.Until(until))
}

func (rc *runContext) expire() {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if left := time.Until(rc.deadline); left > 0 {
		// Extended while this timer was firing.
		rc.timer.Reset(left)
		return
	}
	rc.endLocked(context.DeadlineExceeded)
}

func (rc *runContext) end(err error) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.endLocked(err)
}

func (rc *runContext) endLocked(err error) {
	if rc.err != nil {
		return
	}
	rc.err = err
	rc.timer.Stop()
	close(rc.done)
}

func (rc *runContext) Deadline() (time.Time, bool) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.deadline, true
}

func (rc *runContext) Done() <-chan struct{} { return rc.done }

func (rc *runContext) Err() error {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.err
}

func (rc *runContext) Value(key any) any {
	if key == (runContextKey{}) {
		return rc
	}
	return rc.Context.Value(key)
}
