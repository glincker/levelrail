package runtimesettings

// Status page notice windows for failed pipelines, restores, moves and held builds.
const (
	KeyPipelineFailureNoticeDays = "pipeline.failure_notice_days"
	KeyPublishLockNoticeHours    = "deploy.publish_lock_notice_hours"
	KeyRestoreFailureNoticeDays  = "restore.failure_notice_days"
)

func init() {
	// ref: a56b5d97883a
	Register(Definition{
		Key: KeyPipelineFailureNoticeDays, Category: CategoryObservability, Kind: KindInt, Default: "0",
		Env: "APP_PIPELINE_FAILURE_NOTICE_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 365),
		Title:       "Failed pipeline notice (days)",
		Description: "Days an unattended pipeline failure stays on Status. 0 keeps it until the next success.",
	})
	Register(Definition{
		Key: KeyRestoreFailureNoticeDays, Category: CategoryObservability, Kind: KindInt, Default: "14",
		Env: "APP_RESTORE_FAILURE_NOTICE_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 365),
		Title:       "Failed restore or move notice (days)",
		Description: "Days a failed restore or move stays on Status. 0 keeps it until the next success.",
	})
	Register(Definition{
		Key: KeyPublishLockNoticeHours, Category: CategoryDeploys, Kind: KindInt, Default: "0",
		Env: "APP_PUBLISH_LOCK_NOTICE_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 720),
		Title:       "Locked publishing notice (hours)",
		Description: "Hours a held build waits before Status mentions it. 0 shows it at once.",
	})
}
