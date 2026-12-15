package reconcile

import (
	"sync"
	"time"
)

// EnvRequeueMax caps the backoff of Result.RequeueAfter.
const EnvRequeueMax = "APP_RECONCILE_REQUEUE_MAX"

const defaultRequeueMax = time.Minute

type requeueState struct {
	mu     sync.Mutex
	streak map[string]int
}

// scheduleRequeue nudges the engine after base, doubling per consecutive
// request for the same controller up to the cap, then spread by jitter; a zero base resets the streak.
func (e *Engine) scheduleRequeue(name string, base time.Duration) {
	rq := &e.requeue
	rq.mu.Lock()
	if base <= 0 {
		delete(rq.streak, name)
		rq.mu.Unlock()
		return
	}
	if rq.streak == nil {
		rq.streak = map[string]int{}
	}
	n := rq.streak[name]
	rq.streak[name] = n + 1
	rq.mu.Unlock()

	limit := e.requeueLimit()
	delay := base
	d, ok, active := e.retry.admit(name, time.Now())
	if !ok {
		// Parked until the next full resync instead of hot looping.
		return
	}
	if active {
		time.AfterFunc(e.jittered(d), func() {
			e.markControllerDirty(name)
			e.nudgeOnly()
		})
		return
	}
	for i := 0; i < n && delay < limit; i++ {
		delay *= 2
	}
	if delay > limit {
		delay = limit
	}
	if e.isSlow(name) {
		// A controller out of retry budget waits the full cap and is counted as shed.
		delay = limit
		e.pressure.shed.Add(1)
	}
	delay = e.jittered(delay)
	time.AfterFunc(delay, func() {
		e.markControllerDirty(name)
		e.nudgeOnly()
	})
}
