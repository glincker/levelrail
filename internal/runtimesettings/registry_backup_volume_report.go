package runtimesettings

// KeyBackupVolumeReportMaxFiles caps how many files the post-restore volume report walks.
const KeyBackupVolumeReportMaxFiles = "backup.volume_report_max_files"

func init() {
	// ref: 6c8904f765c4
	Register(Definition{
		Key: KeyBackupVolumeReportMaxFiles, Category: CategoryRetention, Kind: KindInt, Default: "200000",
		Env: "APP_BACKUP_VOLUME_REPORT_MAX_FILES", Apply: ApplyLive, CheckValue: intRangeCheck(100, 5000000),
		Title:       "Volume restore report file limit",
		Description: "Most files the report counts in a restored volume, from 100 to 5000000. A larger volume is reported as a partial count and the restore itself is unaffected. The next volume restore uses a changed value.",
	})
}
