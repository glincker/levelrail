package main

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	volumeUsageDefaultThreshold = 85.0
	volumeUsageDefaultInterval  = time.Hour
	volumeUsageCheckEvery       = time.Minute
	volumeUsageDefaultTotalPath = "/var/lib/docker"
)

type volumeUsageDocker interface {
	ListNamedVolumes(ctx context.Context) ([]docker.NamedVolume, error)
}

type volumeUsageServices interface {
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
}

type volumeUsageWriter interface {
	WriteSamples(ctx context.Context, samples []telemetry.Sample) error
}

// volumeUsage samples app volume sizes and lists them for the alert evaluator.
// Capacity is the filesystem under the Docker data root, since volumes have no quota.
type volumeUsage struct {
	docker   volumeUsageDocker
	services volumeUsageServices
	writer   volumeUsageWriter
	total    func() int64
	interval func() time.Duration
	logger   *slog.Logger
}

// ListVolumes satisfies alerting.VolumeSource with IDs shaped <app>/<volume>.
func (v *volumeUsage) ListVolumes(ctx context.Context) ([]alerting.VolumeRef, error) {
	svcs, err := v.services.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	var out []alerting.VolumeRef
	for _, s := range svcs {
		for _, vol := range s.Volumes {
			out = append(out, alerting.VolumeRef{ID: s.Name + "/" + vol.Name, Name: vol.Name, App: s.Name})
		}
	}
	return out, nil
}

// SampleInterval is the live sampling interval; the alert lookback follows it.
func (v *volumeUsage) SampleInterval() time.Duration {
	if v.interval != nil {
		if d := v.interval(); d > 0 {
			return d
		}
	}
	return volumeUsageDefaultInterval
}

// sample writes used and total bytes for each app volume the daemon reports a size for.
func (v *volumeUsage) sample(ctx context.Context, at time.Time) error {
	_, err := v.sampleIfAny(ctx, at)
	return err
}

// sampleIfAny skips the daemon entirely when no app declares a volume.
func (v *volumeUsage) sampleIfAny(ctx context.Context, at time.Time) (bool, error) {
	refs, err := v.ListVolumes(ctx)
	if err != nil || len(refs) == 0 {
		return false, err
	}
	named, err := v.docker.ListNamedVolumes(ctx)
	if err != nil {
		return true, err
	}
	sizes := make(map[string]int64, len(named))
	for _, n := range named {
		if n.SizeBytes >= 0 {
			sizes[n.Name] = n.SizeBytes
		}
	}
	total := float64(v.total())
	if total <= 0 {
		return true, nil
	}
	var samples []telemetry.Sample
	for _, ref := range refs {
		used, ok := sizes[ref.Name]
		if !ok {
			continue
		}
		id := alerting.VolumeResourceID(ref.ID)
		samples = append(samples,
			telemetry.Sample{ResourceID: id, Metric: alerting.MetricVolumeUsedBytes, Timestamp: at, Value: float64(used)},
			telemetry.Sample{ResourceID: id, Metric: alerting.MetricVolumeTotalBytes, Timestamp: at, Value: total},
		)
	}
	if len(samples) == 0 {
		return true, nil
	}
	return true, v.writer.WriteSamples(ctx, samples)
}

// run samples at start and then once per live interval until ctx ends.
func (v *volumeUsage) run(ctx context.Context, check time.Duration) {
	tick := time.NewTicker(check)
	defer tick.Stop()
	var last time.Time
	for {
		if now := time.Now(); last.IsZero() || now.Sub(last) >= v.SampleInterval() {
			asked, err := v.sampleIfAny(ctx, now.UTC())
			if err != nil && ctx.Err() == nil {
				v.logger.Warn("volume usage sample failed", slog.String("error", err.Error()))
			}
			if asked {
				last = now
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// volumeUsageThreshold reads the alert percent from env; unset or invalid uses the default.
func volumeUsageThreshold(logger *slog.Logger) func() float64 {
	raw := os.Getenv("APP_ALERT_VOLUME_USAGE_THRESHOLD_PERCENT")
	val := volumeUsageDefaultThreshold
	if raw != "" {
		p, err := strconv.ParseFloat(raw, 64)
		if err != nil || p <= 0 || p > 100 {
			logger.Warn("invalid APP_ALERT_VOLUME_USAGE_THRESHOLD_PERCENT, using the default", slog.String("value", raw))
		} else {
			val = p
		}
	}
	return func() float64 { return val }
}

// wireVolumeUsage enables volume_usage alert rules and starts the sampler.
func wireVolumeUsage(ctx context.Context, e *alerting.Engine, d volumeUsageDocker, svcs volumeUsageServices, w volumeUsageWriter, interval func() time.Duration, logger *slog.Logger) {
	path := os.Getenv("APP_VOLUME_USAGE_TOTAL_PATH")
	if path == "" {
		path = volumeUsageDefaultTotalPath
	}
	v := &volumeUsage{docker: d, services: svcs, writer: w, logger: logger, interval: interval, total: func() int64 { return filesystemTotalBytes(path) }}
	e.SetVolumeUsage(v, volumeUsageThreshold(logger))
	go v.run(ctx, volumeUsageCheckEvery)
}
