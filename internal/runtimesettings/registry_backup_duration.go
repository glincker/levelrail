package runtimesettings

// Keys for the backup duration and replica lag alerts.
const (
	KeyBackupDurationPercent    = "backup.duration_regression_percent"
	KeyBackupDurationBaseline   = "backup.duration_regression_baseline"
	KeyBackupDurationMinSeconds = "backup.duration_regression_min_seconds"
	KeyDatabaseReplicaLagAlert  = "databases.replica_lag_alert_seconds"
)

func init() {
	// ref: f8709f94999a
	Register(Definition{
		Key: KeyBackupDurationPercent, Category: CategoryRetention, Kind: KindInt, Default: "100",
		Env: "APP_BACKUP_DURATION_REGRESSION_PERCENT", Apply: ApplyLive, CheckValue: intRangeCheck(0, 10000),
		Title:       "Flag a backup this percent slower than usual",
		Description: "A backup_duration alert fires when the newest successful backup took this percent longer than the typical earlier run. 0 turns the check off.",
	})
	Register(Definition{
		Key: KeyBackupDurationBaseline, Category: CategoryRetention, Kind: KindInt, Default: "5",
		Env: "APP_BACKUP_DURATION_REGRESSION_BASELINE", Apply: ApplyLive, CheckValue: intRangeCheck(1, 30),
		Title:       "Earlier backups used for the usual duration",
		Description: "How many earlier successful backups of the same database or volume set its usual duration. A resource needs more backups than this before it is checked.",
	})
	Register(Definition{
		Key: KeyBackupDurationMinSeconds, Category: CategoryRetention, Kind: KindInt, Default: "60",
		Env: "APP_BACKUP_DURATION_REGRESSION_MIN_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 86400),
		Title:       "Shortest backup the duration alert considers (seconds)",
		Description: "A newest backup that took less than this is never flagged as slow.",
	})
	Register(Definition{
		Key: KeyDatabaseReplicaLagAlert, Category: CategoryDeploys, Kind: KindInt, Default: "300",
		Env: "APP_DB_REPLICA_LAG_ALERT_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 86400),
		Title:       "Alert when a read copy lags this many seconds",
		Description: "A replica_lag alert fires while any read copy's replay lag is past this many seconds. 0 turns the check off.",
	})
}
