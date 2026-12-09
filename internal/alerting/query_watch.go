package alerting

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// KindQueryWatch is platform-wide: it fires while any watched saved query meets its condition.
const KindQueryWatch Kind = "query_watch"

// QueryWatchBreach is one watch whose condition holds. Only the watch id and the condition are carried,
// never the database, the statement or any result value; the watch status shows the names to those allowed.
type QueryWatchBreach struct {
	WatchID   string
	Condition string
	Threshold float64
}

// QueryWatchSource runs the watches that are due and returns those currently breaching. A watch that
// failed to run is not a breach; its error shows as the watch's own state.
type QueryWatchSource interface {
	QueryWatchBreaches(ctx context.Context, now time.Time) ([]QueryWatchBreach, error)
}

// EvaluateQueryWatch fires while at least one watch breaches and clears when none does.
func EvaluateQueryWatch(ctx context.Context, src QueryWatchSource, r Rule, now time.Time) (Rule, string, error) {
	// ref: f9463c429a2e
	breaches, err := src.QueryWatchBreaches(ctx, now)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: query watches: %w", r.ID, err)
	}
	next := r
	next.LastEvaluatedAt = &now
	var notice string
	if len(breaches) > 0 {
		parts := make([]string, 0, len(breaches))
		for _, b := range breaches {
			parts = append(parts, fmt.Sprintf("watch %s (%s)", b.WatchID, watchCondition(b)))
		}
		notice = "A watched query condition holds. " + strings.Join(parts, "; ")
	}
	return advanceState(next, r, len(breaches) > 0, r.ForDuration, now), notice, nil
}

func watchCondition(b QueryWatchBreach) string {
	if b.Condition == "changes" {
		return "changed"
	}
	return b.Condition + " " + formatWatchNumber(b.Threshold)
}

func formatWatchNumber(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
