package api

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

// liveSampleMinAge is the floor of the age past which a newest sample no longer counts as current.
const liveSampleMinAge = 5 * time.Minute

// liveSampleMaxAge widens with slower collection intervals so an idle cadence never reads as silent.
func (rt *Router) liveSampleMaxAge(ctx context.Context) time.Duration {
	// ref: 47cab5eea377
	if rt.runtimeSettings == nil {
		return liveSampleMinAge
	}
	return max(liveSampleMinAge, telemetry.CumulativeLookback(
		rt.runtimeSettings.Duration(ctx, runtimesettings.KeyMetricsIdleInterval),
		rt.runtimeSettings.Duration(ctx, runtimesettings.KeyMetricsSampleInterval)))
}

// liveSamples drops readings of stopped apps and silent nodes so they are not shown as current.
// The input may be a shared cache entry, so it is copied, never modified. Demo data is seeded once, so it is kept.
func (rt *Router) liveSamples(ctx context.Context, samples []telemetry.Sample) []telemetry.Sample {
	if rt.demo != nil {
		return samples
	}
	cutoff := time.Now().Add(-rt.liveSampleMaxAge(ctx))
	out := make([]telemetry.Sample, 0, len(samples))
	for _, s := range samples {
		if s.Timestamp.IsZero() || !s.Timestamp.Before(cutoff) {
			out = append(out, s)
		}
	}
	return out
}
