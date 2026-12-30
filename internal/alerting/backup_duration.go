package alerting

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// KindBackupDuration is platform-wide: it fires when the newest successful backup took far longer than the ones before it.
const KindBackupDuration Kind = "backup_duration"

// BackupDurationSeries holds how long one resource's succeeded backups took in seconds, newest first.
type BackupDurationSeries struct {
	Resource string
	Seconds  []int64
}

// BackupDurationSource lists the recent succeeded backup durations per database or volume.
type BackupDurationSource interface {
	RecentBackupDurations(ctx context.Context) ([]BackupDurationSeries, error)
}

// BackupDurationPolicy is the live setting set. Percent 0 turns the check off, Baseline is the minimum
// number of earlier backups, and a newest run under MinSeconds is never flagged.
type BackupDurationPolicy struct {
	Percent    int
	Baseline   int
	MinSeconds int
}

// SetBackupDuration enables kind=backup_duration rules; policy is read on every tick so settings apply live.
func (e *Engine) SetBackupDuration(src BackupDurationSource, policy func(context.Context) BackupDurationPolicy) {
	// ref: e2ae099376e9
	e.backupDuration, e.backupDurationPolicy = src, policy
}

// EvaluateBackupDuration runs one KindBackupDuration rule against the median of the Baseline backups
// before the newest one.
func EvaluateBackupDuration(ctx context.Context, source BackupDurationSource, policy BackupDurationPolicy, r Rule, now time.Time) (Rule, string, error) {
	next := r
	next.LastEvaluatedAt = &now
	if policy.Percent <= 0 || policy.Baseline <= 0 {
		next.PendingSince, next.Firing, next.FiringSince = nil, false, nil
		return next, "", nil
	}
	series, err := source.RecentBackupDurations(ctx)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: read backup durations: %w", r.ID, err)
	}
	var bad []string
	for _, s := range series {
		if len(s.Seconds) <= policy.Baseline || s.Seconds[0] < int64(policy.MinSeconds) {
			continue
		}
		// A sub-second median would flag any run, so it counts as one second.
		median := max(medianInt64(s.Seconds[1:1+policy.Baseline]), 1)
		if s.Seconds[0]*100 <= median*int64(100+policy.Percent) {
			continue
		}
		bad = append(bad, fmt.Sprintf("%s: latest backup took %d seconds, usual is about %d seconds", s.Resource, s.Seconds[0], median))
	}
	v := float64(len(bad))
	next.LastValue = &v
	var notice string
	if len(bad) > 0 {
		notice = "backup duration regression: " + strings.Join(bad, "; ")
	}
	return advanceState(next, r, len(bad) > 0, 0, now), notice, nil
}
