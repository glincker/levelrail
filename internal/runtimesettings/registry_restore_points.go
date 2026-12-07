package runtimesettings

// Upgrade restore point retention keys. The env names are the older knobs, kept as seeds.
const (
	KeyUpdatesRestorePointsKeep    = "updates.restore_points_keep"
	KeyUpdatesRestorePointsMaxMB   = "updates.restore_points_max_mb"
	KeyUpdatesRestorePointsDiskPct = "updates.restore_points_disk_share_pct"
)

func init() {
	// ref: e777ee93efe7
	Register(Definition{
		Key: KeyUpdatesRestorePointsKeep, Category: CategoryDeploys, Kind: KindInt, Default: "3",
		Env: "APP_UPGRADE_RESTORE_POINTS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 50),
		Title:       "Upgrade restore points kept",
		Description: "How many pre-upgrade restore points are kept, from 1 to 50. The oldest are removed after the next upgrade takes a new one.",
	})
	Register(Definition{
		Key: KeyUpdatesRestorePointsMaxMB, Category: CategoryDeploys, Kind: KindInt, Default: "2048",
		Env: "APP_UPGRADE_RESTORE_POINTS_MAX_MB", Apply: ApplyLive, CheckValue: intRangeCheck(64, 1048576),
		Title:       "Upgrade restore points size limit",
		Description: "Most disk the restore points may use together, in MiB, from 64 to 1048576. The newest point always stays.",
	})
	Register(Definition{
		Key: KeyUpdatesRestorePointsDiskPct, Category: CategoryDeploys, Kind: KindInt, Default: "20",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 90),
		Title:       "Restore points disk share warning",
		Description: "Doctor warns when restore points use more than this percent of the data disk, from 1 to 90.",
	})
}
