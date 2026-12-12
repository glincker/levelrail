package api

import (
	"context"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// pipelineCostRate reads the live price per compute minute in millionths; 0 means no estimate.
func (rt *Router) pipelineCostRate(ctx context.Context) int64 {
	// ref: 982045f3f73f
	if rt.runtimeSettings == nil {
		return 0
	}
	return int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyPipelineCostRate))
}

// pipelineRunCost returns a run's compute seconds and its estimated cost at the rate.
func pipelineRunCost(jobs []store.PipelineJob, rate int64) (int64, int64) {
	samples := make([]pipeline.JobSample, 0, len(jobs))
	for _, j := range jobs {
		if j.StartedAt != nil && j.FinishedAt != nil {
			samples = append(samples, pipeline.JobSample{DurationSeconds: int64(j.FinishedAt.Sub(*j.StartedAt).Seconds())})
		}
	}
	secs := pipeline.ComputeSeconds(samples)
	return secs, pipeline.CostMicros(secs, rate)
}
