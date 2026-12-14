package runtimesettings

// KeyBackupRestoreProbeTimeoutSeconds bounds the table and row probe run after a restore.
const KeyBackupRestoreProbeTimeoutSeconds = "backup.restore_probe_timeout_seconds"

func init() {
	// ref: bf89d67515cc
	Register(Definition{
		Key: KeyBackupRestoreProbeTimeoutSeconds, Category: CategoryRetention, Kind: KindInt, Default: "30",
		Env: "APP_BACKUP_RESTORE_PROBE_TIMEOUT_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 600),
		Title:       "Restore verification probe time limit",
		Description: "Seconds the table and row count probe may run against a database after a restore, from 1 to 600. A probe that runs longer fails the verification report with a timeout reason; the restore itself is unaffected. The next restore uses a changed value.",
	})
}
