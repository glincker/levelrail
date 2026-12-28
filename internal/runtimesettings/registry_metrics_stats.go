package runtimesettings

import "time"

// Limits of one collection tick: parallel container stats reads and the deadline of each.
const (
	KeyMetricsStatsConcurrency = "metrics.stats_concurrency"
	KeyMetricsStatsTimeout     = "metrics.stats_timeout"
)

func init() {
	// ref: f7245bc9c068
	Register(Definition{
		Key: KeyMetricsStatsConcurrency, Category: CategoryObservability, Kind: KindInt, Default: "4",
		Env: "APP_METRICS_STATS_CONCURRENCY", Apply: ApplyLive, CheckValue: intRangeCheck(1, 32),
		Title:       "Parallel metric reads",
		Description: "Most containers whose stats are read at the same time, from 1 to 32.",
	})
	Register(Definition{
		Key: KeyMetricsStatsTimeout, Category: CategoryObservability, Kind: KindDuration, Default: "10s",
		Env: "APP_METRICS_STATS_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, time.Minute),
		Title:       "Metric read deadline",
		Description: "Longest one container stats read may take before that sample is skipped.",
	})
}
