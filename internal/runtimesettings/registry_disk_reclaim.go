package runtimesettings

// Auto reclaim on low disk setting keys.
const (
	KeyDiskAutoReclaim         = "disk.auto_reclaim"
	KeyDiskAutoReclaimCooldown = "disk.auto_reclaim_cooldown_minutes"
)

func init() {
	Register(Definition{
		Key: KeyDiskAutoReclaim, Category: CategoryRetention, Kind: KindBool, Default: "false",
		Env: "APP_DISK_AUTO_RECLAIM", Apply: ApplyLive,
		Title:       "Reclaim space when the disk runs low",
		Description: "When the disk guard drops to low, remove unused images and idle build cache once. Images on the keep list, running containers, volumes and anything a build or deploy is using are never touched. Needs the cleanup policy turned on, otherwise nothing is reclaimed and cleanup history says so. Respects its preview mode.",
	})
	Register(Definition{
		Key: KeyDiskAutoReclaimCooldown, Category: CategoryRetention, Kind: KindInt, Default: "60",
		Env: "APP_DISK_AUTO_RECLAIM_COOLDOWN_MINUTES", Apply: ApplyLive, CheckValue: intRangeCheck(5, 10080),
		Title:       "Minimum minutes between automatic reclaims",
		Description: "After an automatic reclaim, the next one waits at least this long even if the disk drops to low again (5 to 10080).",
	})
}
