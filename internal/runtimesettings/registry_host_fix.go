package runtimesettings

import "time"

const (
	// KeyNodesDiskGrowMinUnused is the smallest unused space worth growing into.
	KeyNodesDiskGrowMinUnused = "nodes.disk_grow.min_unused_mib"
	// KeyCleanupHostCacheDays is the age in days past which host caches are removed.
	KeyCleanupHostCacheDays = "cleanup.host_caches.days"
	// KeyNodesPatchWindowCheck is how often open update windows are looked for.
	KeyNodesPatchWindowCheck = "nodes.patch_window.check_interval"
)

func init() {
	// ref: 3b24194f2c97
	Register(Definition{
		Key: KeyNodesPatchWindowCheck, Category: CategoryNetworking, Kind: KindDuration, Default: "5m",
		Env: "APP_NODES_PATCH_WINDOW_CHECK_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, time.Hour),
		Title: "Update window: check interval", Description: "How often an open security update window is looked for.",
	})
	Register(Definition{
		Key: KeyNodesDiskGrowMinUnused, Category: CategoryNetworking, Kind: KindInt, Default: "1024",
		Env: "APP_NODES_DISK_GROW_MIN_UNUSED_MIB", Apply: ApplyLive, CheckValue: intRangeCheck(64, 1<<20),
		Title: "Grow disk: smallest gain (MiB)", Description: "Growing the root disk is offered only when at least this much is unused.",
	})
	Register(Definition{
		Key: KeyCleanupHostCacheDays, Category: CategoryRetention, Kind: KindInt, Default: "30",
		Env: "APP_CLEANUP_HOST_CACHE_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 3650),
		Title: "Host cleanup: journal age (days)", Description: "System journal files older than this are removed; 0 keeps them.",
	})
}
