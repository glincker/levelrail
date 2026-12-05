package runtimesettings

// Registered keys for failed deploy repair sessions.
const (
	KeyRepairMaxAttempts          = "fixit.repair_max_attempts"
	KeyRepairSettleSeconds        = "fixit.repair_settle_seconds"
	KeyRepairVerifyTimeoutSeconds = "fixit.repair_verify_timeout_seconds"
)

func init() {
	// ref: e6c46f32a653
	registerLimit(Definition{
		Key: KeyRepairMaxAttempts, Category: CategoryDeploys, Default: "3", Env: "APP_REPAIR_MAX_ATTEMPTS", Apply: ApplyLive,
		Title:       "Repair attempts per failed deploy",
		Description: "Most approved fixes one repair session may try before it stops. From 1 to 20. The next approval uses a changed value.",
	}, 1, 20)
	registerLimit(Definition{
		Key: KeyRepairSettleSeconds, Category: CategoryDeploys, Default: "30", Env: "APP_REPAIR_SETTLE_SECONDS", Apply: ApplyLive,
		Title:       "Repair settle time",
		Description: "Seconds a repaired release must stay healthy before the session reports it fixed. From 0 to 3600.",
	}, 0, 3600)
	registerLimit(Definition{
		Key: KeyRepairVerifyTimeoutSeconds, Category: CategoryDeploys, Default: "900", Env: "APP_REPAIR_VERIFY_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Repair verification timeout",
		Description: "Seconds a repair deploy may take to become healthy before the attempt counts as not fixed. From 30 to 86400.",
	}, 30, 86400)
}
