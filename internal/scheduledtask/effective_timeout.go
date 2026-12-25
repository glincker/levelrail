package scheduledtask

import (
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// EffectiveTimeout is the attempt limit a run of task gets now; background applies to http jobs only.
func (r *Runner) EffectiveTimeout(task store.ScheduledTask, background bool) time.Duration {
	// ref: b37f33127a91
	if task.Mode == store.ScheduledTaskModeHTTP {
		return r.httpTimeout(task, store.ScheduledTaskHTTP{Background: background})
	}
	return r.attemptTimeout(task)
}

// Busy says why a run of task started now would not simply start, empty when it would.
func (r *Runner) Busy(task store.ScheduledTask) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, running := r.inFlight[task.ID]; running {
		return "a run is in progress"
	}
	if r.perApp[task.ServiceName] >= r.limits().MaxConcurrentPerApp {
		return "the app already runs its maximum number of jobs"
	}
	return ""
}
