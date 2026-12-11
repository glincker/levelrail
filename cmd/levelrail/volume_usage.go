package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	volumeUsageDefaultInterval  = time.Hour
	volumeUsageCheckEvery       = time.Minute
	volumeUsageDefaultTotalPath = "/var/lib/docker"
	volumeUsageLegacyPercentEnv = "APP_ALERT_VOLUME_USAGE_THRESHOLD_PERCENT"
	volumeUsagePercentEnv       = "APP_VOLUMES_USAGE_ALERT_PERCENT"
)

type volumeUsageServices interface {
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
}

type volumeUsageWriter interface {
	WriteSamples(ctx context.Context, samples []telemetry.Sample) error
}

// volumeNode is one node's volume sizes and the capacity of the disk they sit on; zero capacity is unknown.
type volumeNode struct {
	volumes     []docker.NamedVolume
	total, free int64
}

// volumeUsage samples app volume sizes on every node and lists them for the alert evaluator.
type volumeUsage struct {
	node     func(ctx context.Context, nodeID string) (volumeNode, error)
	services volumeUsageServices
	writer   volumeUsageWriter
	interval func() time.Duration
	logger   *slog.Logger
}

// ListVolumes satisfies alerting.VolumeSource.
func (v *volumeUsage) ListVolumes(ctx context.Context) ([]alerting.VolumeRef, error) {
	svcs, err := v.services.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	return alerting.ServiceVolumes(svcs), nil
}

// SampleInterval is the live sampling interval.
func (v *volumeUsage) SampleInterval() time.Duration {
	if v.interval != nil {
		if d := v.interval(); d > 0 {
			return d
		}
	}
	return volumeUsageDefaultInterval
}

func (v *volumeUsage) sample(ctx context.Context, at time.Time) error {
	_, err := v.sampleIfAny(ctx, at)
	return err
}

// sampleIfAny asks only the nodes that hold an app volume, so an idle node costs nothing.
// One unreachable node is reported and the rest are still sampled.
func (v *volumeUsage) sampleIfAny(ctx context.Context, at time.Time) (bool, error) {
	refs, err := v.ListVolumes(ctx)
	if err != nil || len(refs) == 0 {
		return false, err
	}
	byNode := map[string][]alerting.VolumeRef{}
	for _, ref := range refs {
		byNode[ref.NodeID] = append(byNode[ref.NodeID], ref)
	}
	var (
		samples []telemetry.Sample
		errs    []error
	)
	for nodeID, nodeRefs := range byNode {
		n, err := v.node(ctx, nodeID)
		if err != nil {
			errs = append(errs, fmt.Errorf("node %q: %w", nodeID, err))
			continue
		}
		if n.total <= 0 {
			continue
		}
		sizes := make(map[string]int64, len(n.volumes))
		for _, vol := range n.volumes {
			if vol.SizeBytes >= 0 {
				sizes[vol.Name] = vol.SizeBytes
			}
		}
		for _, ref := range nodeRefs {
			used, ok := sizes[ref.DockerName]
			if !ok {
				continue
			}
			id := alerting.VolumeResourceID(ref.ID)
			samples = append(samples,
				telemetry.Sample{ResourceID: id, Metric: alerting.MetricVolumeUsedBytes, Timestamp: at, Value: float64(used)},
				telemetry.Sample{ResourceID: id, Metric: alerting.MetricVolumeTotalBytes, Timestamp: at, Value: float64(n.total)},
				telemetry.Sample{ResourceID: id, Metric: alerting.MetricVolumeFreeBytes, Timestamp: at, Value: float64(n.free)},
			)
		}
	}
	if len(samples) > 0 {
		if err := v.writer.WriteSamples(ctx, samples); err != nil {
			errs = append(errs, err)
		}
	}
	return true, errors.Join(errs...)
}

// run samples at start and then once per live interval until ctx ends.
func (v *volumeUsage) run(ctx context.Context, check time.Duration) {
	var last time.Time
	footprint.After(ctx, 0, check, func(ctx context.Context) {
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < v.SampleInterval() {
			return
		}
		asked, err := v.sampleIfAny(ctx, now.UTC())
		if err != nil && ctx.Err() == nil {
			v.logger.Warn("volume usage sample failed", slog.String("error", err.Error()))
		}
		if asked {
			last = now
		}
	})
}

// keepLegacyVolumePercent carries the older env name over to the runtime setting's seed.
func keepLegacyVolumePercent(logger *slog.Logger) {
	old := os.Getenv(volumeUsageLegacyPercentEnv)
	if old == "" || os.Getenv(volumeUsagePercentEnv) != "" {
		return
	}
	if err := os.Setenv(volumeUsagePercentEnv, old); err != nil {
		logger.Warn("could not carry over "+volumeUsageLegacyPercentEnv, slog.String("error", err.Error()))
	}
}
