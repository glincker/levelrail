package runtimesettings

// Freshness thresholds of the recovery readiness verdict.
const (
	KeyBackupsReadinessBackupAgeHours = "backups.readiness_max_backup_age_hours"
	KeyBackupsReadinessVerifyAgeHours = "backups.readiness_max_verify_age_hours"
	KeyBackupsReadinessCopyLagHours   = "backups.readiness_max_copy_lag_hours"
	KeyBackupsReadinessRunningHours   = "backups.readiness_max_running_hours"
)

func init() {
	// ref: 22333dad87d9
	Register(Definition{
		Key: KeyBackupsReadinessBackupAgeHours, Category: CategoryRetention, Kind: KindInt, Default: "30",
		Env: "APP_BACKUP_READINESS_MAX_BACKUP_AGE_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 8760), HigherIsWeaker: true,
		Title:       "Recovery readiness: oldest acceptable backup",
		Description: "Hours, from 1 to 8760. A resource whose newest backup is older than this is not reported as ready. The next readiness check uses a changed value.",
	})
	Register(Definition{
		Key: KeyBackupsReadinessVerifyAgeHours, Category: CategoryRetention, Kind: KindInt, Default: "336",
		Env: "APP_BACKUP_READINESS_MAX_VERIFY_AGE_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 8760), HigherIsWeaker: true,
		Title:       "Recovery readiness: oldest acceptable verified restore",
		Description: "Hours, from 1 to 8760. A resource whose last passed restore drill is older than this is not reported as ready. The next readiness check uses a changed value.",
	})
	Register(Definition{
		Key: KeyBackupsReadinessCopyLagHours, Category: CategoryRetention, Kind: KindInt, Default: "6",
		Env: "APP_BACKUP_READINESS_MAX_COPY_LAG_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 8760), HigherIsWeaker: true,
		Title:       "Recovery readiness: allowed off-box copy delay",
		Description: "Hours, from 1 to 8760. A newest backup still waiting for its second copy longer than this puts the resource at risk. The next readiness check uses a changed value.",
	})
	Register(Definition{
		Key: KeyBackupsReadinessRunningHours, Category: CategoryRetention, Kind: KindInt, Default: "6",
		Env: "APP_BACKUP_READINESS_MAX_RUNNING_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 8760), HigherIsWeaker: true,
		Title:       "Recovery readiness: longest believable running backup",
		Description: "Hours, from 1 to 8760. A backup still marked running after this has an unknown outcome and the resource is not reported as ready. The next readiness check uses a changed value.",
	})
}
