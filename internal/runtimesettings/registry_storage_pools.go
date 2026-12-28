package runtimesettings

// KeyStoragePoolScrubInterval schedules scrubs of ZFS and Btrfs pools.
const KeyStoragePoolScrubInterval = "disk_health.pool_scrub_interval"

func init() {
	// ref: fe1c789cb91c
	Register(Definition{
		Key: KeyStoragePoolScrubInterval, Category: CategoryObservability, Kind: KindString, CheckValue: checkNonNegativeDuration, Default: "0s",
		Env: "APP_POOL_SCRUB_INTERVAL", Apply: ApplyLive,
		Title:       "Storage pool scrub interval",
		Description: "How often each ZFS pool and Btrfs filesystem of this server is scrubbed. 0 schedules none, for hosts where the system already does it.",
	})
}
