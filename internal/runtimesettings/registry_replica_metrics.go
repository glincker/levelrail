package runtimesettings

// KeyMetricsMaxReplicaSeries caps the replica slots whose CPU and memory are stored separately.
const KeyMetricsMaxReplicaSeries = "metrics.max_replica_series"

func init() {
	// ref: 4f56fe05a357
	Register(Definition{
		Key: KeyMetricsMaxReplicaSeries, Category: CategoryObservability, Kind: KindInt, Default: "10",
		Env: "APP_METRICS_MAX_REPLICA_SERIES", Apply: ApplyLive, CheckValue: intRangeCheck(0, 50),
		Title:       "Per replica metric series",
		Description: "Most replicas per app whose CPU and memory are also stored one by one, from 0 (off) to 50. Apps with one replica store none.",
	})
}
