package telemetry

import (
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// Per replica series are stored under the app's resource ID as <prefix><base metric>.<slot>.
const replicaMetricPrefix = "replica_"

// ReplicaMetric names one replica slot's series of a base metric.
func ReplicaMetric(metric string, replica int) string {
	// ref: 65155127b793
	return replicaMetricPrefix + metric + "." + strconv.Itoa(replica)
}

// HasReplicaSeries reports whether the collector stores metric per replica.
func HasReplicaSeries(metric string) bool {
	return metric == "cpu_percent" || metric == "memory_usage_bytes"
}

type replicaKey struct {
	resourceID, metric string
}

// replicaUsage keeps the larger reading when a rollout briefly has two containers in one slot.
type replicaUsage map[replicaKey]float64

func (u replicaUsage) add(resourceID string, replica int, s docker.ContainerStats, haveCPU bool) {
	u.keep(resourceID, ReplicaMetric("memory_usage_bytes", replica), float64(s.MemoryUsageBytes))
	if haveCPU {
		u.keep(resourceID, ReplicaMetric("cpu_percent", replica), s.CPUPercent)
	}
}

func (u replicaUsage) keep(resourceID, metric string, v float64) {
	k := replicaKey{resourceID, metric}
	u[k] = max(u[k], v)
}

func (u replicaUsage) samples(at time.Time) []Sample {
	out := make([]Sample, 0, len(u))
	for k, v := range u {
		out = append(out, Sample{ResourceID: k.resourceID, Metric: k.metric, Timestamp: at, Value: v})
	}
	return out
}
