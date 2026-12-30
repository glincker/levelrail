package runtimesettings

// Ages after which something left switched off is worth a reminder.
const (
	KeyPausedBackupDays  = "schedules.paused_backup_days"
	KeyPausedMonitorDays = "schedules.paused_monitor_days"
	KeyDisabledTaskDays  = "schedules.disabled_task_days"
)

func init() {
	// ref: b11fd945709b
	Register(Definition{
		Key: KeyPausedBackupDays, Category: CategoryDeploys, Kind: KindInt, Default: "3",
		Env: "APP_PAUSED_BACKUP_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 365),
		Title:       "Days before a paused backup is reported",
		Description: "A paused backup schedule whose last good backup is older than this shows in Needs attention.",
	})
	Register(Definition{
		Key: KeyPausedMonitorDays, Category: CategoryDeploys, Kind: KindInt, Default: "7",
		Env: "APP_PAUSED_MONITOR_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 365),
		Title:       "Days before a paused monitor is reported",
		Description: "A paused monitor whose last result is older than this shows in Needs attention.",
	})
	Register(Definition{
		Key: KeyDisabledTaskDays, Category: CategoryDeploys, Kind: KindInt, Default: "14",
		Env: "APP_DISABLED_TASK_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 365),
		Title:       "Days before a disabled task is reported",
		Description: "A turned off scheduled task that last ran, or was created, longer ago than this shows in Needs attention.",
	})
}
