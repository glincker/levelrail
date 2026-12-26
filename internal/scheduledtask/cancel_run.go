package scheduledtask

import (
	"context"
	"errors"
)

// Docker cannot signal an exec process, so only the wait ends.
const cancelledExecMessage = "cancelled by the operator; the command may still be running inside the app container"

const cancelledHTTPMessage = "cancelled by the operator; the app may still be handling the request"

func isCancelled(ctx context.Context) bool {
	// ref: fd724b41b735
	return errors.Is(context.Cause(ctx), ErrRunCancelled)
}

func (r *Runner) trackStop(ctx context.Context, runID string) (context.Context, func()) {
	if runID == "" {
		return ctx, func() {}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	r.mu.Lock()
	if r.stops == nil {
		r.stops = map[string]context.CancelCauseFunc{}
	}
	r.stops[runID] = cancel
	r.mu.Unlock()
	return ctx, func() {
		r.mu.Lock()
		delete(r.stops, runID)
		r.mu.Unlock()
		cancel(nil)
	}
}

// CancelRun stops an in-flight run; false means this process is not running it.
func (r *Runner) CancelRun(runID string) bool {
	r.mu.Lock()
	cancel, ok := r.stops[runID]
	r.mu.Unlock()
	if ok {
		cancel(ErrRunCancelled)
	}
	return ok
}
