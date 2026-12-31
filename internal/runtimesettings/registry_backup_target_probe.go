package runtimesettings

import "time"

// KeyBackupTargetProbeInterval is how often every backup target is checked.
const KeyBackupTargetProbeInterval = "backup.target_probe_interval"

func init() {
	// ref: c6eee521420b
	Register(Definition{
		Key: KeyBackupTargetProbeInterval, Category: CategoryRetention, Kind: KindDuration, Default: "24h",
		Env: "APP_BACKUP_TARGET_PROBE_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 7*24*time.Hour),
		Title:       "Backup target test interval",
		Description: "How often every backup target is checked with its stored credentials. The check only reads and writes nothing, so missing write or delete permission shows in the manual connection test or the next backup. A failing target shows in the attention list. 0 turns the check off.",
	})
}
