package runtimesettings

import (
	"context"
	"time"
)

// Disk autopilot setting keys.
const (
	KeyDiskAutopilot            = "disk.autopilot"
	KeyDiskAutopilotThreshold   = "disk.autopilot_threshold_free_percent"
	KeyDiskAutopilotMaxMB       = "disk.autopilot_max_reclaim_mb"
	KeyDiskAutopilotCooldown    = "disk.autopilot_cooldown_minutes"
	KeyDiskAutopilotCacheDays   = "disk.autopilot_cache_max_age_days"
	KeyDiskAutopilotDigestHours = "disk.autopilot_digest_interval_hours"
)

func init() {
	// ref: e18efdfe645b
	Register(Definition{
		Key: KeyDiskAutopilot, Category: CategoryRetention, Kind: KindBool, Default: "false",
		Env: "APP_DISK_AUTOPILOT", Apply: ApplyLive,
		Title:       "Disk cleanup autopilot",
		Description: "When on and free space drops below the threshold, remove dangling images and idle build cache within a per run cap. Named volumes, data directories and anything an app references are never touched. Off means previews only.",
	})
	Register(Definition{
		Key: KeyDiskAutopilotThreshold, Category: CategoryRetention, Kind: KindInt, Default: "12",
		Env: "APP_DISK_AUTOPILOT_THRESHOLD_FREE_PERCENT", Apply: ApplyLive, CheckValue: intRangeCheck(1, 90),
		Title:       "Autopilot free space threshold (percent)",
		Description: "The autopilot acts only when free disk space is below this percent (1 to 90).",
	})
	Register(Definition{
		Key: KeyDiskAutopilotMaxMB, Category: CategoryRetention, Kind: KindInt, Default: "5120",
		Env: "APP_DISK_AUTOPILOT_MAX_RECLAIM_MB", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1048576),
		Title:       "Autopilot reclaim cap per run (MB)",
		Description: "One autopilot run never removes more than this many MB. Larger candidates are listed as held (1 to 1048576).",
	})
	Register(Definition{
		Key: KeyDiskAutopilotCooldown, Category: CategoryRetention, Kind: KindInt, Default: "360",
		Env: "APP_DISK_AUTOPILOT_COOLDOWN_MINUTES", Apply: ApplyLive, CheckValue: intRangeCheck(5, 10080),
		Title:       "Autopilot cooldown (minutes)",
		Description: "After an autopilot run that removed something, the next one waits at least this long (5 to 10080).",
	})
	Register(Definition{
		Key: KeyDiskAutopilotCacheDays, Category: CategoryRetention, Kind: KindInt, Default: "7",
		Env: "APP_DISK_AUTOPILOT_CACHE_MAX_AGE_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 365),
		Title:       "Autopilot build cache age (days)",
		Description: "The autopilot removes only build cache idle for at least this many days (1 to 365).",
	})
	Register(Definition{
		Key: KeyDiskAutopilotDigestHours, Category: CategoryRetention, Kind: KindInt, Default: "168",
		Env: "APP_DISK_AUTOPILOT_DIGEST_INTERVAL_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 2160),
		Title:       "Autopilot digest interval (hours)",
		Description: "How often the autopilot sends its reclaimed, held and nearly full nodes digest through the notification channels. 0 turns the digest off (0 to 2160).",
	})
}

// DiskAutopilotSettings mirrors janitor.AutopilotSettings so this registry does
// not import the janitor, which would pull it into every settings consumer.
type DiskAutopilotSettings struct {
	Enabled              bool
	ThresholdFreePercent float64
	MaxReclaimBytes      int64
	Cooldown             time.Duration
	CacheMaxAge          time.Duration
	DigestEvery          time.Duration
}

// DiskAutopilot reads the live autopilot settings.
func (s *Service) DiskAutopilot(ctx context.Context) DiskAutopilotSettings {
	return DiskAutopilotSettings{
		Enabled:              s.Bool(ctx, KeyDiskAutopilot),
		ThresholdFreePercent: float64(s.Int(ctx, KeyDiskAutopilotThreshold)),
		MaxReclaimBytes:      int64(s.Int(ctx, KeyDiskAutopilotMaxMB)) << 20,
		Cooldown:             time.Duration(s.Int(ctx, KeyDiskAutopilotCooldown)) * time.Minute,
		CacheMaxAge:          time.Duration(s.Int(ctx, KeyDiskAutopilotCacheDays)) * 24 * time.Hour,
		DigestEvery:          time.Duration(s.Int(ctx, KeyDiskAutopilotDigestHours)) * time.Hour,
	}
}
