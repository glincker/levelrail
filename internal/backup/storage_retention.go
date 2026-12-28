package backup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Why a backup stays under a shorter retention.
const (
	StaysByRule       = "retention"
	StaysPinned       = "pinned"
	StaysRestored     = store.BackupKeptRestored
	StaysReferenced   = store.BackupKeptReferenced
	StaysPointInTime  = "point_in_time"
	StaysContinuous   = "continuous_copy"
	StaysSecondCopy   = "second_copy"
	StaysEarlierOwner = "earlier_owner"
)

// StorageRetentionResource is what a shorter retention would do to one resource.
type StorageRetentionResource struct {
	Kind       string         `json:"kind"`
	Resource   string         `json:"resource"`
	Delete     int            `json:"delete_count"`
	Keep       int            `json:"keep_count"`
	FreedBytes int64          `json:"freed_bytes"`
	Stays      map[string]int `json:"stays"`
}

// StorageRetentionPlan is a preview only: it removes nothing.
type StorageRetentionPlan struct {
	KeepNewest int                        `json:"keep"`
	Days       int                        `json:"days"`
	Delete     int                        `json:"delete_count"`
	FreedBytes int64                      `json:"freed_bytes"`
	Resources  []StorageRetentionResource `json:"resources"`
}

// VolumeRetentionPolicies returns the active policy of every volume in rows, keyed by resource.
func VolumeRetentionPolicies(ctx context.Context, r VolumePolicyLookup, rows []store.BackupObjectRow) (map[string]RetentionPolicy, error) {
	// ref: f23dfc6773fb
	out := map[string]RetentionPolicy{}
	for _, row := range rows {
		if row.Kind != store.BackupObjectVolume {
			continue
		}
		if _, done := out[row.Resource]; done {
			continue
		}
		service, volume, _ := strings.Cut(row.Resource, "/")
		p, err := r.GetVolumeBackupPolicy(ctx, service, volume)
		if err != nil && !errors.Is(err, store.ErrVolumeBackupPolicyNotFound) {
			return nil, fmt.Errorf("backup: read retention of volume %q: %w", row.Resource, err)
		}
		out[row.Resource] = RetentionPolicy{Daily: p.RetainDaily, Weekly: p.RetainWeekly, Monthly: p.RetainMonthly}
	}
	return out, nil
}

// PlanStorageRetention previews the scheduled prune with a count and an age rule on every resource. Like
// the prune it counts a resource's backups on all targets; only those on targetID are reported.
func PlanStorageRetention(rows []store.BackupObjectRow, policies map[string]RetentionPolicy, targetID string, keep, days int, now time.Time) StorageRetentionPlan {
	plan := StorageRetentionPlan{KeepNewest: keep, Days: days, Resources: []StorageRetentionResource{}}
	groups := map[[2]string][]store.BackupObjectRow{}
	for _, r := range rows {
		if r.Status == store.BackupStatusSucceeded {
			groups[[2]string{r.Kind, r.Resource}] = append(groups[[2]string{r.Kind, r.Resource}], r)
		}
	}
	olderThan := ""
	if days > 0 {
		olderThan = now.AddDate(0, 0, -days).UTC().Format(time.RFC3339)
	}
	for k, g := range groups {
		res := StorageRetentionResource{Kind: k[0], Resource: k[1], Stays: map[string]int{}}
		var policy RetentionPolicy
		if k[0] == store.BackupObjectVolume {
			policy = policies[k[1]]
		}
		for _, d := range planResource(g, policy, keep, olderThan) {
			switch {
			case d.row.TargetID != targetID:
			case d.stays != "":
				res.Keep++
				res.Stays[d.stays]++
			default:
				res.Delete++
				// Incremental backups share data, so what one of them frees is not known.
				if !IsResticKey(d.row.Key) {
					res.FreedBytes += d.row.SizeBytes
				}
			}
		}
		if res.Delete+res.Keep == 0 {
			continue
		}
		plan.Delete += res.Delete
		plan.FreedBytes += res.FreedBytes
		plan.Resources = append(plan.Resources, res)
	}
	slices.SortFunc(plan.Resources, func(a, b StorageRetentionResource) int {
		if a.FreedBytes != b.FreedBytes {
			return int(min(max(b.FreedBytes-a.FreedBytes, -1), 1))
		}
		return strings.Compare(a.Kind+a.Resource, b.Kind+b.Resource)
	})
	return plan
}

type plannedBackup struct {
	row store.BackupObjectRow
	// stays is why the backup is kept, empty when the prune would delete it.
	stays string
}

// planResource repeats the prune order: the volume policy first, then count or age on what is left.
func planResource(rows []store.BackupObjectRow, policy RetentionPolicy, keep int, olderThan string) []plannedBackup {
	out := make([]plannedBackup, 0, len(rows))
	var pool []store.BackupObjectRow
	for _, r := range rows {
		switch {
		case r.Kind == store.BackupObjectBase:
			out = append(out, plannedBackup{r, StaysPointInTime})
		case r.Kind == store.BackupObjectCopy:
			out = append(out, plannedBackup{r, StaysSecondCopy})
		case strings.Contains(r.Key, store.ContinuousCopyMarker):
			out = append(out, plannedBackup{r, StaysContinuous})
		case r.EarlierOwner:
			out = append(out, plannedBackup{r, StaysEarlierOwner})
		case r.Pinned:
			out = append(out, plannedBackup{r, StaysPinned})
		default:
			pool = append(pool, r)
		}
	}
	slices.SortStableFunc(pool, func(a, b store.BackupObjectRow) int { return strings.Compare(b.StartedAt, a.StartedAt) })

	items := make([]RetentionItem, 0, len(pool))
	for _, r := range pool {
		if at, err := time.Parse(time.RFC3339, r.StartedAt); err == nil {
			items = append(items, RetentionItem{ID: r.HistoryID, At: at, Empty: r.Empty})
		}
	}
	expired := ExpiredByPolicy(items, policy)
	// Empty backups are counted apart, and the newest one with files survives age while only empty ones follow it.
	left := map[bool]int{}
	protected := ""
	if i := slices.IndexFunc(pool, func(r store.BackupObjectRow) bool { return !r.Empty }); i > 0 {
		protected = pool[i].HistoryID
	}
	for _, r := range pool {
		// A backup something still needs keeps its record, so it still counts below.
		unwanted := slices.Contains(expired, r.HistoryID)
		if unwanted && r.KeptFor == "" {
			out = append(out, plannedBackup{row: r})
			continue
		}
		unwanted = unwanted || (keep > 0 && left[r.Empty] >= keep) || (olderThan != "" && r.StartedAt < olderThan && r.HistoryID != protected)
		left[r.Empty]++
		switch {
		case !unwanted:
			out = append(out, plannedBackup{r, StaysByRule})
		case r.KeptFor != "":
			out = append(out, plannedBackup{r, r.KeptFor})
		default:
			out = append(out, plannedBackup{row: r})
		}
	}
	return out
}
