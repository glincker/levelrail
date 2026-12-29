package docker

import (
	"context"
	"os"
	"strconv"

	"golang.org/x/sync/errgroup"
)

const (
	envStatsConcurrency     = "APP_METRICS_STATS_CONCURRENCY"
	defaultStatsConcurrency = 4
)

// StatsOutcome is one container's sample or why it could not be read.
type StatsOutcome struct {
	Stats ContainerStats
	Err   error
}

// StatsMany samples containers a few at a time, so the daemon is not flooded.
// Results keep the order of ids.
func StatsMany(ctx context.Context, si StatsInspector, ids []string) []StatsOutcome {
	// ref: 246285983a34
	limit, err := strconv.Atoi(os.Getenv(envStatsConcurrency))
	if err != nil || limit <= 0 {
		limit = defaultStatsConcurrency
	}
	out := make([]StatsOutcome, len(ids))
	var g errgroup.Group
	g.SetLimit(limit)
	for i, id := range ids {
		g.Go(func() error {
			out[i].Stats, out[i].Err = si.Stats(ctx, id)
			return nil
		})
	}
	_ = g.Wait()
	return out
}
