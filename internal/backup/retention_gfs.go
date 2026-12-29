package backup

import (
	"fmt"
	"slices"
	"sort"
	"time"
)

// RetentionPolicy keeps the newest backup of each of the last Daily days,
// Weekly ISO weeks and Monthly months that have one. A zero policy keeps
// everything (it expires nothing).
type RetentionPolicy struct {
	Daily   int
	Weekly  int
	Monthly int
}

// Active reports whether any bucket count is set.
func (p RetentionPolicy) Active() bool {
	return p.Daily > 0 || p.Weekly > 0 || p.Monthly > 0
}

// RetentionItem is one backup candidate for retention.
type RetentionItem struct {
	ID string
	At time.Time
	// Empty backups fill their own buckets, never those of backups holding files.
	Empty bool
}

// RetentionDecision says what one prune would do with one backup. Reasons is
// empty exactly when the backup would be deleted.
type RetentionDecision struct {
	ID      string
	At      time.Time
	Reasons []string
}

// Keep reasons reported by PlanRetention.
const (
	ReasonNewest  = "newest"
	ReasonDaily   = "daily"
	ReasonWeekly  = "weekly"
	ReasonMonthly = "monthly"
)

// PlanRetention decides, newest first, what a prune under p keeps and why. A
// zero policy keeps everything with no reason. ExpiredByPolicy is its delete list.
func PlanRetention(items []RetentionItem, p RetentionPolicy) []RetentionDecision {
	sorted := append([]RetentionItem(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At.After(sorted[j].At) })
	out := make([]RetentionDecision, len(sorted))
	for i, it := range sorted {
		out[i] = RetentionDecision{ID: it.ID, At: it.At}
	}
	if !p.Active() || len(sorted) == 0 {
		return out
	}
	bucket := func(empty bool, limit int, reason string, key func(time.Time) string) {
		if limit <= 0 {
			return
		}
		seen := map[string]bool{}
		for i, it := range sorted {
			k := key(it.At.UTC())
			if it.Empty != empty || seen[k] {
				continue
			}
			if len(seen) >= limit {
				return
			}
			seen[k] = true
			out[i].Reasons = append(out[i].Reasons, reason)
		}
	}
	for _, empty := range []bool{false, true} {
		if i := slices.IndexFunc(sorted, func(it RetentionItem) bool { return it.Empty == empty }); i >= 0 {
			out[i].Reasons = append(out[i].Reasons, ReasonNewest)
		}
		bucket(empty, p.Daily, ReasonDaily, func(t time.Time) string { return t.Format("2006-01-02") })
		bucket(empty, p.Weekly, ReasonWeekly, func(t time.Time) string {
			y, w := t.ISOWeek()
			return fmt.Sprintf("%d-W%02d", y, w)
		})
		bucket(empty, p.Monthly, ReasonMonthly, func(t time.Time) string { return t.Format("2006-01") })
	}
	return out
}

// ExpiredByPolicy returns the IDs of items no bucket of p wants to keep. The
// newest item is always kept so a policy can never empty a history. Buckets
// count only periods that actually hold a backup, so a gap in backups does
// not shrink what is kept.
func ExpiredByPolicy(items []RetentionItem, p RetentionPolicy) []string {
	if !p.Active() || len(items) == 0 {
		return nil
	}
	var expired []string
	for _, d := range PlanRetention(items, p) {
		if len(d.Reasons) == 0 {
			expired = append(expired, d.ID)
		}
	}
	return expired
}
