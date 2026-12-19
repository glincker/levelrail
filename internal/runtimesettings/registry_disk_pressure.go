package runtimesettings

import "context"

// DiskPressure is the live ladder read from settings: used percent rungs and free-space floors in MiB.
type DiskPressure struct {
	WarnPct, PreviewPct, BlockPct int
	WarnFreeMB, BlockFreeMB       int
}

// DiskPressure reads the ladder on every call so a change applies without a restart.
func (s *Service) DiskPressure(ctx context.Context) DiskPressure {
	return DiskPressure{
		WarnPct:     s.Int(ctx, KeyDiskPressureWarnPct),
		PreviewPct:  s.Int(ctx, KeyDiskPressurePreviewPct),
		BlockPct:    s.Int(ctx, KeyDiskPressureBlockPct),
		WarnFreeMB:  s.Int(ctx, KeyDiskLowFreeMB),
		BlockFreeMB: s.Int(ctx, KeyDiskCriticalFreeMB),
	}
}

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
