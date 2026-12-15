package cloudflarehub

import (
	"context"
	"sync"
)

// fanoutGate is one process-wide slot pool so hub reads and favicon fetches share a single cap.
type fanoutGate struct {
	mu       sync.Mutex
	inflight int
	wake     chan struct{}
}

var gate = &fanoutGate{wake: make(chan struct{})}

// AcquireFanout waits for a free slot under the live FanoutLimit; call release exactly once.
func AcquireFanout(ctx context.Context) (release func(), err error) {
	// ref: d142593635c6
	for {
		gate.mu.Lock()
		if gate.inflight < FanoutLimit() {
			gate.inflight++
			gate.mu.Unlock()
			var once sync.Once
			return func() { once.Do(releaseFanout) }, nil
		}
		wake := gate.wake
		gate.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func releaseFanout() {
	gate.mu.Lock()
	gate.inflight--
	close(gate.wake)
	gate.wake = make(chan struct{})
	gate.mu.Unlock()
}
