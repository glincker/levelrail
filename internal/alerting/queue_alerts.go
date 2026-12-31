package alerting

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/autoscale"
)

// Queue rules watch one job queue, named in Metric as "queue:<database>/<queue>".
const (
	// KindQueueBacklog fires while waiting jobs stay above Threshold for ForDuration.
	KindQueueBacklog Kind = "queue_backlog"
	// KindQueueFailures fires when more than Threshold jobs failed within the last ForDuration.
	KindQueueFailures Kind = "queue_failures"
)

// EnvQueueMaxFailures caps the failure threshold, which bounds how many failures one check reads.
const EnvQueueMaxFailures = "APP_QUEUES_ALERT_MAX_FAILURES"

const defaultQueueMaxFailures = 1000

// QueueSource reads queue counts of a database an app links. An error means unknown.
type QueueSource interface {
	QueueWaiting(ctx context.Context, app string, ref autoscale.Ref) (int64, error)
	QueueFailedSince(ctx context.Context, app string, ref autoscale.Ref, since time.Time, limit int) (int64, error)
}

// IsQueueKind reports whether k watches a job queue.
func IsQueueKind(k Kind) bool { return k == KindQueueBacklog || k == KindQueueFailures }

// QueueMaxFailures is the highest threshold a queue_failures rule may ask for.
func QueueMaxFailures() int {
	// ref: 4c319f2ad32d
	if n, err := strconv.Atoi(os.Getenv(EnvQueueMaxFailures)); err == nil && n > 0 {
		return n
	}
	return defaultQueueMaxFailures
}

// ValidateQueueRule checks the fields a queue rule needs.
func ValidateQueueRule(r Rule) error {
	if _, ok := autoscale.ParseRef(r.Metric); !ok {
		return fmt.Errorf("metric must be queue:<database>/<queue> for a %s rule", r.Kind)
	}
	if r.Threshold < 0 || r.ForDuration < 0 {
		return errors.New("threshold and for_duration must not be negative")
	}
	if r.Kind != KindQueueFailures {
		return nil
	}
	if r.ForDuration <= 0 {
		return fmt.Errorf("for_duration is the window to count failures in and is required for a %s rule", r.Kind)
	}
	if limit := QueueMaxFailures(); r.Threshold > float64(limit) {
		return fmt.Errorf("threshold must be at most %d for a %s rule", limit, r.Kind)
	}
	return nil
}

// EvaluateQueueRule moves one queue rule by one tick. On an error the rule must be left
// as it is: an unreadable queue neither fires nor resolves.
func EvaluateQueueRule(ctx context.Context, src QueueSource, r Rule, now time.Time) (Rule, string, error) {
	ref, ok := autoscale.ParseRef(r.Metric)
	app, isApp := strings.CutPrefix(r.ResourceID, "service:")
	if !ok || !isApp {
		return r, "", errors.New("not a queue rule of an app")
	}
	next := r
	next.LastEvaluatedAt = &now
	limit := int(r.Threshold) + 1
	var n int64
	var err error
	if r.Kind == KindQueueBacklog {
		n, err = src.QueueWaiting(ctx, app, ref)
	} else {
		n, err = src.QueueFailedSince(ctx, app, ref, now.Add(-r.ForDuration), limit)
	}
	if err != nil {
		return r, "", err
	}
	value := float64(n)
	next.LastValue = &value
	// A failure count already covers its window, so only a backlog has to hold.
	hold := r.ForDuration
	if r.Kind == KindQueueFailures {
		hold = 0
	}
	next = advanceState(next, r, value > r.Threshold, hold, now)
	// advanceState pends for one tick before it fires; a zero hold fires at once.
	if hold == 0 && value > r.Threshold && !next.Firing {
		next.PendingSince, next.FiringSince, next.Firing = &now, &now, true
	}
	if !next.Firing {
		return next, "", nil
	}
	if r.Kind == KindQueueBacklog {
		return next, fmt.Sprintf("Queue %s (database %s): %d jobs waiting, above %g.", ref.Queue, ref.Database, n, r.Threshold), nil
	}
	atLeast := ""
	if int(n) >= limit {
		atLeast = "at least "
	}
	return next, fmt.Sprintf("Queue %s (database %s): %s%d jobs failed in the last %s, above %g.", ref.Queue, ref.Database, atLeast, n, r.ForDuration, r.Threshold), nil
}
