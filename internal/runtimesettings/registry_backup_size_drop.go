package runtimesettings

// KeyBackupSizeDropPercent is how much smaller than usual a backup must be to be flagged.
const KeyBackupSizeDropPercent = "backup.size_drop_percent"

// KeyBackupSizeDropWindow is how many earlier successful backups form the usual size.
const KeyBackupSizeDropWindow = "backup.size_drop_window"

// KeyBackupSizeDropMinHistory keeps a young database, whose size still swings, from warning.
const KeyBackupSizeDropMinHistory = "backup.size_drop_min_history"

func init() {
	// ref: 74ff796d0b0f
	Register(Definition{
		Key: KeyBackupSizeDropPercent, Category: CategoryRetention, Kind: KindInt, Default: "50",
		Env: "APP_BACKUP_SIZE_DROP_PERCENT", Apply: ApplyLive, CheckValue: intRangeCheck(0, 100),
		Title:       "Smaller backup warning (percent)",
		Description: "A successful database backup this much smaller than the earlier ones is flagged in its history. 0 turns the warning off.",
	})
	Register(Definition{
		Key: KeyBackupSizeDropWindow, Category: CategoryRetention, Kind: KindInt, Default: "5",
		Env: "APP_BACKUP_SIZE_DROP_WINDOW", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Smaller backup warning: backups compared",
		Description: "How many earlier successful backups form the usual size.",
	})
	Register(Definition{
		Key: KeyBackupSizeDropMinHistory, Category: CategoryRetention, Kind: KindInt, Default: "3",
		Env: "APP_BACKUP_SIZE_DROP_MIN_HISTORY", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Smaller backup warning: minimum history",
		Description: "No warning until this many earlier successful backups exist. Capped at the number compared.",
	})
}
