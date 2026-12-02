package runtimesettings

// Keys for backups stored on the control plane host's own disk (local targets).
const (
	KeyBackupLocalKeep      = "backup.local_keep"
	KeyBackupLocalMinFreeMB = "backup.local_min_free_mb"
)

func init() {
	Register(Definition{
		Key: KeyBackupLocalKeep, Category: CategoryRetention, Kind: KindInt, Default: "5",
		Env: "APP_BACKUP_LOCAL_KEEP", Apply: ApplyLive, CheckValue: intRangeCheck(0, 365),
		Title:       "Local backups to keep",
		Description: "How many scheduled backups stay on a local disk target when the database or volume has no count or age rule of its own. The newest backup is never removed. 0 turns this default off.",
	})
	Register(Definition{
		Key: KeyBackupLocalMinFreeMB, Category: CategoryRetention, Kind: KindInt, Default: "512",
		Env: "APP_BACKUP_LOCAL_MIN_FREE_MB", Apply: ApplyLive, CheckValue: intRangeCheck(0, 10_000_000),
		Title:       "Skip local backup below free disk (MB)",
		Description: "A backup to a local disk target is skipped, with a warning, when the disk has less free space than this. 0 uses the APP_MIN_BACKUP_DISK_MB floor instead.",
	})
}
