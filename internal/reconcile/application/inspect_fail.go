package application

import (
	"context"
	"log/slog"
	"sync"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

const reasonInspectFailed = "InspectFailed"

// InspectFailureRecorder is the optional store hook behind the persisted
// inspect failure. *store.DB satisfies it structurally.
type InspectFailureRecorder interface {
	RecordInspectFailure(ctx context.Context, serviceName, image, reason string) (string, error)
	RecoverInspectFailure(ctx context.Context, serviceName, image, attemptID, runningImageID string) error
}

// WithInspectFailThreshold sets how many consecutive reconciles of one image
// must fail to inspect before the attempt is recorded failed. A nil func or
// n <= 0 never records, which is the default.
func WithInspectFailThreshold(n func(context.Context) int) Option {
	return func(c *Controller) { c.inspectFailThreshold = n }
}

// inspectTrack is the per-image inspect history of this process.
type inspectTrack struct {
	image    string
	fails    int
	recorded bool
	attempt  string // row this process failed, empty after a restart
	served   bool
	checked  bool
}

// trackInspect turns a long Docker outage into a failed attempt and undoes
// it on recovery. A daemon blip stays below the threshold and never writes.
func (c *Controller) trackInspect(ctx context.Context, desired *store.DesiredService, result reconcile.Result) {
	rec, ok := c.rollouts.(InspectFailureRecorder)
	if !ok || !c.replicaIndexes.holdsPrimary() {
		return
	}
	trackInspectFailure(ctx, rec, &c.inspectMu, &c.inspect, c.inspectFailThreshold, c.serviceName, desired.Image, c.servingImageID, result)
}

// trackInspectFailure is the threshold logic shared by a plain controller and a spread wrapper's aggregate.
func trackInspectFailure(ctx context.Context, rec InspectFailureRecorder, mu *sync.Mutex, slot **inspectTrack, threshold func(context.Context) int, service, image, servingImageID string, result reconcile.Result) {
	if threshold == nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	// A new image starts a fresh count so an old outage never fails a new attempt.
	if *slot == nil || (*slot).image != image {
		*slot = &inspectTrack{image: image}
	}
	t := *slot
	switch {
	case isReady(result):
		t.fails, t.served = 0, true
		// The first ready pass after boot also heals a failure an earlier process recorded.
		if t.recorded || !t.checked {
			if err := rec.RecoverInspectFailure(ctx, service, image, t.attempt, servingImageID); err != nil {
				slog.Warn("reconcile: inspect failure recovery write failed", slog.String("service", service), slog.String("error", err.Error()))
				return
			}
			t.recorded, t.attempt = false, ""
		}
		t.checked = true
	case readyCondition(result).Reason == reasonInspectFailed:
		// A release already seen serving is never overwritten by a daemon outage.
		if t.served {
			return
		}
		t.fails++
		if n := threshold(ctx); n > 0 && t.fails >= n && !t.recorded {
			cause := store.InspectFailureReasonPrefix + readyCondition(result).Message
			id, err := rec.RecordInspectFailure(ctx, service, image, cause)
			if err != nil {
				slog.Warn("reconcile: inspect failure write failed", slog.String("service", service), slog.String("error", err.Error()))
				return
			}
			t.recorded, t.attempt = id != "", id
		}
	default:
		// Only consecutive failures count.
		t.fails = 0
	}
}

func readyCondition(r reconcile.Result) reconcile.Condition {
	for _, cond := range r.Conditions {
		if cond.Type == reconcile.ConditionTypeReady {
			return cond
		}
	}
	return reconcile.Condition{}
}
