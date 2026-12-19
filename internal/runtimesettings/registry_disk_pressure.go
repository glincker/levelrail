package runtimesettings

// Keys for the disk pressure ladder, used percent of the filesystem.
const (
	KeyDiskPressureWarnPct    = "disk.pressure_warn_pct"
	KeyDiskPressurePreviewPct = "disk.pressure_preview_pct"
	KeyDiskPressureBlockPct   = "disk.pressure_block_pct"
)

func init() {
	// ref: fbaad48c4f60
	Register(Definition{
		Key: KeyDiskPressureWarnPct, Category: CategoryRetention, Kind: KindInt, Default: "0",
		Env: "APP_DISK_PRESSURE_WARN_PCT", Apply: ApplyLive, CheckValue: intRangeCheck(0, 100),
		Title:       "Disk pressure warn (percent used)",
		Description: "Used percent of a disk at which the ladder reaches warn and an alert is raised (0 to 100, 0 leaves the free space floors in charge). Also the successor to APP_VOLUMES_USAGE_ALERT_PERCENT for filesystem pressure.",
	})
	Register(Definition{
		Key: KeyDiskPressurePreviewPct, Category: CategoryRetention, Kind: KindInt, Default: "0",
		Env: "APP_DISK_PRESSURE_PREVIEW_PCT", Apply: ApplyLive, CheckValue: intRangeCheck(0, 100),
		Title:       "Disk pressure preview (percent used)",
		Description: "Used percent at which the cleanup dry run is shown for one confirm, nothing is removed on its own (0 to 100, 0 turns the rung off).",
	})
	Register(Definition{
		Key: KeyDiskPressureBlockPct, Category: CategoryRetention, Kind: KindInt, Default: "0",
		Env: "APP_DISK_PRESSURE_BLOCK_PCT", Apply: ApplyLive, CheckValue: intRangeCheck(0, 100),
		Title:       "Disk pressure block (percent used)",
		Description: "Used percent at which builds, pulls and backups are refused (0 to 100, 0 leaves the critical free space floor in charge).",
	})
}
