package runtimesettings

import "time"

// Keys for the scheduled local control plane backup.
const (
	KeyCPBackupInterval  = "cp_backup.interval"
	KeyCPBackupRetain    = "cp_backup.retain"
	KeyCPBackupMinFreeMB = "cp_backup.min_free_mb"
	// KeyCPBackupAutomaticRetain bounds the safety snapshots taken around upgrades.
	KeyCPBackupAutomaticRetain = "cp_backup.automatic_retain"
)

func init() {
	Register(Definition{
		Key: KeyCPBackupInterval, Category: CategoryRetention, Kind: KindDuration, Default: "24h",
		Env: "APP_CONTROL_PLANE_BACKUP_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 365*24*time.Hour),
		Title:       "Local control plane backup interval",
		Description: "How often Levelrail snapshots its own database and settings to the local backup folder. 0 turns scheduled snapshots off. A change applies on the next check.",
	})
	Register(Definition{
		Key: KeyCPBackupRetain, Category: CategoryRetention, Kind: KindInt, Default: "5",
		Env: "APP_CONTROL_PLANE_BACKUP_RETAIN", Apply: ApplyLive, CheckValue: intRangeCheck(1, 365),
		Title:       "Local control plane backups to keep",
		Description: "How many scheduled snapshots stay on disk, from 1 to 365. Older ones are deleted after each run. The newest good snapshot is never deleted and manual snapshots are never touched.",
	})
	Register(Definition{
		Key: KeyCPBackupAutomaticRetain, Category: CategoryRetention, Kind: KindInt, Default: "15",
		Env: "APP_CONTROL_PLANE_BACKUP_AUTOMATIC_RETAIN", Apply: ApplyLive, CheckValue: intRangeCheck(1, 365),
		Title:       "Automatic control plane backups to keep",
		Description: "How many safety snapshots taken before upgrades, rollbacks and database migrations stay on disk, from 1 to 365. One scheduled upgrade can take 3, so the default covers about 10 upgrades. Manual snapshots are never touched.",
	})
	Register(Definition{
		Key: KeyCPBackupMinFreeMB, Category: CategoryRetention, Kind: KindInt, Default: "512",
		Env: "APP_CONTROL_PLANE_BACKUP_MIN_FREE_MB", Apply: ApplyLive, CheckValue: intRangeCheck(0, 10_000_000),
		Title:       "Skip local backup below free disk (MB)",
		Description: "A scheduled snapshot is skipped, with a warning, when the disk holding the backup folder has less free space than this plus the size of the database. 0 turns the guard off.",
	})
}
