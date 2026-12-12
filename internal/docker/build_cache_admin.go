package docker

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	dockertypes "github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/build"
	"github.com/docker/docker/api/types/filters"
)

// BuildCacheRecord is one BuildKit cache record with the fields the build center shows.
type BuildCacheRecord struct {
	ID          string
	Type        string
	Description string
	SizeBytes   int64
	InUse       bool
	Shared      bool
	UsageCount  int
	CreatedAt   time.Time
	LastUsedAt  time.Time
	// Engine names a non-BuildKit source of the record, empty for BuildKit.
	Engine string
	// Parents are the IDs of records this one builds on; the daemon keeps a record while a kept child needs it.
	Parents []string
}

// BuildCacheAdmin lists and prunes the BuildKit cache of one node.
type BuildCacheAdmin interface {
	BuildCacheRecords(ctx context.Context) ([]BuildCacheRecord, error)
	PruneBuildCacheOlderThan(ctx context.Context, olderThan time.Duration) (PruneBuildCacheResult, error)
}

// BuildCacheRecords lists every cache record in the daemon's BuildKit instance, largest first.
func (c *Client) BuildCacheRecords(ctx context.Context) ([]BuildCacheRecord, error) {
	// Ask for the build cache only: a full report also sizes every volume and container.
	du, err := c.cli.DiskUsage(ctx, dockertypes.DiskUsageOptions{Types: []dockertypes.DiskUsageObject{dockertypes.BuildCacheObject}})
	if err != nil {
		return nil, fmt.Errorf("docker: build cache records: %w", err)
	}
	out := make([]BuildCacheRecord, 0, len(du.BuildCache))
	for _, r := range du.BuildCache {
		if r == nil {
			continue
		}
		rec := BuildCacheRecord{
			ID: r.ID, Type: r.Type, Description: r.Description, SizeBytes: r.Size,
			InUse: r.InUse, Shared: r.Shared, UsageCount: r.UsageCount, CreatedAt: r.CreatedAt,
		}
		if r.LastUsedAt != nil {
			rec.LastUsedAt = *r.LastUsedAt
		}
		rec.Parents = append(rec.Parents, r.Parents...)
		out = append(out, rec)
	}
	if extra, err := c.extraRecords(ctx); err == nil {
		out = append(out, extra...)
	} else {
		slog.Debug("extra build cache records unavailable", slog.String("error", err.Error()))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SizeBytes > out[j].SizeBytes })
	return out, nil
}

// PruneBuildCacheOlderThan removes cache records unused for olderThan; records an
// in-flight build holds are never touched.
func (c *Client) PruneBuildCacheOlderThan(ctx context.Context, olderThan time.Duration) (PruneBuildCacheResult, error) {
	report, err := c.cli.BuildCachePrune(ctx, build.CachePruneOptions{
		All:     true,
		Filters: filters.NewArgs(filters.Arg("until", olderThan.String())),
	})
	if err != nil {
		return PruneBuildCacheResult{}, fmt.Errorf("docker: prune build cache: %w", err)
	}
	res := PruneBuildCacheResult{}
	if report != nil {
		res = PruneBuildCacheResult{Removed: report.CachesDeleted, ReclaimedBytes: report.SpaceReclaimed}
	}
	if extra, err := c.extraPrune(ctx, olderThan); err == nil {
		res.Removed = append(res.Removed, extra.Removed...)
		res.ReclaimedBytes += extra.ReclaimedBytes
		res.Skipped = extra.Skipped
	} else {
		slog.Debug("extra build cache prune failed", slog.String("error", err.Error()))
	}
	return res, nil
}

// PlanBuildCachePrune picks the records a prune of olderThan would remove: idle
// for at least that long and not in use. olderThan 0 selects every idle record.
func PlanBuildCachePrune(records []BuildCacheRecord, olderThan time.Duration, now time.Time) []BuildCacheRecord {
	var out []BuildCacheRecord
	for _, r := range records {
		if r.InUse {
			continue
		}
		last := r.LastUsedAt
		if last.IsZero() {
			last = r.CreatedAt
		}
		if olderThan > 0 && now.Sub(last) < olderThan {
			continue
		}
		out = append(out, r)
	}
	return out
}
