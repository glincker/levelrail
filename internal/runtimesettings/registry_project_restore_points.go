package runtimesettings

// Registered keys for project restore points.
const (
	KeyProjectRestorePointsMax        = "projects.restore_points_max"
	KeyProjectRestorePointTimeoutSec  = "projects.restore_point_timeout_seconds"
	KeyProjectRestorePointPollSeconds = "projects.restore_point_poll_seconds"
)

func init() {
	// ref: 50921ce67172
	registerLimit(Definition{
		Key: KeyProjectRestorePointsMax, Category: CategoryObservability, Default: "10", Env: "LEVELRAIL_PROJECT_RESTORE_POINTS_MAX", Apply: ApplyLive,
		Title:       "Restore points kept per project",
		Description: "Most restore points one project keeps; creating one more drops the oldest and releases the backups it held. From 1 to 100. The next create uses a changed value.",
	}, 1, 100)
	registerLimit(Definition{
		Key: KeyProjectRestorePointTimeoutSec, Category: CategoryObservability, Default: "3600", Env: "LEVELRAIL_PROJECT_RESTORE_POINT_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Restore point time limit",
		Description: "Seconds one restore point create or restore may run before it is marked failed. From 60 to 86400. The next run uses a changed value.",
	}, 60, 86400)
	registerLimit(Definition{
		Key: KeyProjectRestorePointPollSeconds, Category: CategoryObservability, Default: "3", Apply: ApplyLive,
		Title:       "Restore point progress check interval",
		Description: "Seconds between checks of a running backup or restore while a restore point is created or restored. From 1 to 60. The next run uses a changed value.",
	}, 1, 60)
}
