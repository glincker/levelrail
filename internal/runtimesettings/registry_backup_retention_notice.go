package runtimesettings

// When a scheduled backup cleanup is worth a notice, and how long the notice stays.
const (
	KeyBackupRetentionNoticeAbove = "backup.retention_notice_above"
	KeyBackupRetentionNoticeDays  = "backup.retention_notice_days"
)

func init() {
	// ref: ddaeafdc8e1f
	Register(Definition{
		Key: KeyBackupRetentionNoticeAbove, Category: CategoryRetention, Kind: KindInt, Default: "10",
		Env: "APP_BACKUP_RETENTION_NOTICE_ABOVE", Apply: ApplyLive, CheckValue: intRangeCheck(0, 100000),
		Title:       "Removed backups before a notice",
		Description: "When scheduled retention removes more backups of one database or volume than this in one run, it is logged, saved to the audit log and shown under needs attention. From 0 to 100000.",
	})
	Register(Definition{
		Key: KeyBackupRetentionNoticeDays, Category: CategoryRetention, Kind: KindInt, Default: "7",
		Env: "APP_BACKUP_RETENTION_NOTICE_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 90),
		Title:       "Days a retention notice stays",
		Description: "How many days a notice about backups removed by retention stays under needs attention, from 1 to 90.",
	})
}
