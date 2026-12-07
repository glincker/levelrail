package alerting

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// UnprotectedResource is a database or app volume with no working backup.
type UnprotectedResource struct {
	Resource string
	// NeverRan is true when a schedule exists but no backup has completed yet.
	NeverRan bool
}

// UnprotectedBackupSource lists the non-scratch resources that have no backup schedule or never ran.
type UnprotectedBackupSource interface {
	UnprotectedBackups(ctx context.Context) ([]UnprotectedResource, error)
}

// UnprotectedBackupPolicy is the live setting: whether scheduled but never run resources count.
type UnprotectedBackupPolicy struct {
	IncludeNeverRan bool
}

// EvaluateBackupUnprotected runs one KindBackupUnprotected rule. The rule's ForDuration is the
// grace period, so a resource created a moment ago does not page anyone.
func EvaluateBackupUnprotected(ctx context.Context, source UnprotectedBackupSource, policy UnprotectedBackupPolicy, r Rule, now time.Time) (Rule, string, error) {
	next := r
	next.LastEvaluatedAt = &now
	items, err := source.UnprotectedBackups(ctx)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: read backup coverage: %w", r.ID, err)
	}
	var none, never []string
	for _, it := range items {
		switch {
		case !it.NeverRan:
			none = append(none, it.Resource)
		case policy.IncludeNeverRan:
			never = append(never, it.Resource)
		}
	}
	sort.Strings(none)
	sort.Strings(never)
	v := float64(len(none) + len(never))
	next.LastValue = &v
	var notice string
	if len(none)+len(never) > 0 {
		var parts []string
		if len(none) > 0 {
			parts = append(parts, "no backup schedule: "+strings.Join(none, ", "))
		}
		if len(never) > 0 {
			parts = append(parts, "scheduled but no backup has completed: "+strings.Join(never, ", "))
		}
		notice = "unprotected resources: " + strings.Join(parts, "; ")
	}
	return advanceState(next, r, v > 0, r.ForDuration, now), notice, nil
}
