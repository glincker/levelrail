package runtimesettings

import "time"

// Docker disk usage read bounds, shared by the status and doctor cards.
const (
	KeyDiskUsageFetchTimeout = "disk.usage_fetch_timeout"
	KeyDiskUsageMaxAgeFactor = "disk.usage_max_age_factor"
)

func init() {
	// ref: b2be5aa41773
	Register(Definition{
		Key: KeyDiskUsageFetchTimeout, Category: CategoryObservability, Kind: KindDuration, Default: "30s",
		Env: "APP_DISK_USAGE_FETCH_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 5*time.Minute),
		Title:       "Docker disk usage read timeout",
		Description: "How long one Docker disk usage read may run, from 1s to 5m. A read that hangs is abandoned so the next refresh can start.",
	})
	Register(Definition{
		Key: KeyDiskUsageMaxAgeFactor, Category: CategoryObservability, Kind: KindInt, Default: "10",
		Env: "APP_DISK_USAGE_MAX_AGE_FACTOR", Apply: ApplyLive, CheckValue: intRangeCheck(2, 1000),
		Title:       "Docker disk usage oldest value shown",
		Description: "A held Docker disk usage value older than this many times the cache lifetime (2 to 1000) is no longer shown, so a stuck read cannot present old numbers as current.",
	})
}
