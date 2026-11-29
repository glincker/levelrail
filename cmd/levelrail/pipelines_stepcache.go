package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/glincker/levelrail/internal/build/cachebudget"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const pipelineStepCacheSubdir = "pipeline-step-cache"

// newPipelineStepCache opens the step cache beside the build cache when one is
// configured. A failure is logged and returns nil: steps then run uncached.
func newPipelineStepCache(logger *slog.Logger) *pipeline.DiskStepCache {
	dir := filepath.Join(dataDirFromEnv(), pipelineStepCacheSubdir)
	if base := os.Getenv("APP_BUILD_CACHE_DIR"); base != "" {
		dir = filepath.Join(base, "pipeline-steps")
	}
	c, err := pipeline.NewDiskStepCache(dir)
	if err != nil {
		logger.Error("pipeline step cache unavailable", slog.String("dir", dir), slog.String("error", err.Error()))
		return nil
	}
	return c
}

// pipelineStepCacheLimits reads the live settings and holds the size to the
// builder cache budget so the two together stay within it.
func pipelineStepCacheLimits(rs *runtimesettings.Service) func(context.Context) pipeline.StepCacheLimits {
	budget := cachebudget.BudgetFor(0, 0, 0).MaxUsedBytes
	return func(ctx context.Context) pipeline.StepCacheLimits {
		limit := int64(rs.Limit(ctx, runtimesettings.KeyPipelineStepCacheMaxBytes))
		if budget > 0 && limit > budget {
			limit = budget
		}
		ttl := rs.Duration(ctx, runtimesettings.KeyPipelineStepCacheTTL)
		if ttl < runtimesettings.PipelineStepCacheTTLFloor {
			ttl = runtimesettings.PipelineStepCacheTTLDefault
		}
		return pipeline.StepCacheLimits{MaxBytes: limit, TTL: ttl}
	}
}
