package runtimesettings

import "time"

// Limits on browsing the folders of a volume backup.
const (
	KeyBackupBrowseMaxConcurrent = "backups.browse_max_concurrent"
	KeyBackupBrowseTimeout       = "backups.browse_timeout"
)

func init() {
	// ref: cfe75635a32f
	Register(Definition{
		Key: KeyBackupBrowseMaxConcurrent, Category: CategoryRetention, Kind: KindInt, Default: "2",
		Env: "APP_BACKUP_BROWSE_MAX_CONCURRENT", Apply: ApplyLive, CheckValue: intRangeCheck(1, 32),
		Title:       "Backup folder listings at once",
		Description: "How many backup folder listings may run at the same time, from 1 to 32. Each one reads the whole backup; a request over the limit is refused and can be retried.",
	})
	Register(Definition{
		Key: KeyBackupBrowseTimeout, Category: CategoryRetention, Kind: KindDuration, Default: "2m",
		Env: "APP_BACKUP_BROWSE_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, time.Hour),
		Title:       "Backup folder listing time limit",
		Description: "Longest one backup folder listing may take, from 1s to 1h. Raise it for large backups.",
	})
}
