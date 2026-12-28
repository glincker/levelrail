package telemetry

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/gpu"
)

// Host GPU series; each is the highest value across the host's GPUs.
const (
	MetricHostGPUUtilPercent = "host_gpu_util_percent"
	MetricHostGPUVRAMPercent = "host_gpu_vram_percent"
	MetricHostGPUTempCelsius = "host_gpu_temp_celsius"
)

// HostGPUSamples builds the node series for one reading; a host without GPUs records nothing.
func HostGPUSamples(resourceID string, at time.Time, readings []gpu.Reading) []Sample {
	// ref: 3d2c2ba18ccb
	if len(readings) == 0 {
		return nil
	}
	var util, vram, temp float64
	for _, r := range readings {
		util, temp = max(util, r.UtilizationPercent), max(temp, r.TempCelsius)
		if r.VRAMTotalMiB > 0 {
			vram = max(vram, r.VRAMUsedMiB/r.VRAMTotalMiB*100)
		}
	}
	return []Sample{
		{ResourceID: resourceID, Metric: MetricHostGPUUtilPercent, Timestamp: at, Value: util},
		{ResourceID: resourceID, Metric: MetricHostGPUVRAMPercent, Timestamp: at, Value: vram},
		{ResourceID: resourceID, Metric: MetricHostGPUTempCelsius, Timestamp: at, Value: temp},
	}
}

// RunHostGPU records this host's GPU series every interval until ctx is done. It returns at once.
func RunHostGPU(ctx context.Context, resourceID string, store *DB, runner gpu.Runner, interval time.Duration, logger *slog.Logger) {
	footprint.After(ctx, interval, interval, func(ctx context.Context) {
		samples := HostGPUSamples(resourceID, time.Now(), gpu.Readings(ctx, runner))
		if len(samples) == 0 {
			return
		}
		if err := store.WriteSamples(ctx, samples); err != nil {
			logger.Warn("telemetry: host gpu collection failed", slog.String("error", err.Error()))
		}
	})
}
