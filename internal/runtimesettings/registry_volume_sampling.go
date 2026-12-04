package runtimesettings

import "time"

// KeyVolumesUsageSampleInterval is how often app volume sizes are measured; each pass walks every volume on disk.
const KeyVolumesUsageSampleInterval = "volumes.usage_sample_interval"

func init() {
	// ref: 6b15c7e913b0
	Register(Definition{
		Key: KeyVolumesUsageSampleInterval, Category: CategoryObservability, Kind: KindDuration, Default: "1h",
		Env: "APP_VOLUME_USAGE_SAMPLE_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(5*time.Minute, 24*time.Hour),
		Title:       "Volume size sample interval",
		Description: "How often app volume sizes are measured for usage alerts and history, from 5m to 24h. Docker reads every volume on disk to answer, so a small server should keep this long. A saved change applies within a minute.",
	})
}
