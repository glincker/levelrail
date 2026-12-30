package runtimesettings

// Time machine settings: what is recorded and how long it is kept.
const (
	KeyTimeMachineEnabled    = "time_machine.enabled"
	KeyTimeMachineSettleSecs = "time_machine.settle_seconds"
	KeyTimeMachineKeepDays   = "time_machine.keep_days"
	KeyTimeMachineKeepMax    = "time_machine.keep_max"
	KeyTimeMachineRetryMax   = "time_machine.retry_max_seconds"
)

func init() {
	// ref: 5df3857a2cb8
	Register(Definition{
		Key: KeyTimeMachineEnabled, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Env: "APP_TIME_MACHINE_ENABLED", Apply: ApplyLive,
		Title:       "Time machine",
		Description: "Record the state of the server after each change, so it can be compared and restored. Env values are never recorded.",
	})
	Register(Definition{
		Key: KeyTimeMachineSettleSecs, Category: CategoryDeploys, Kind: KindInt, Default: "60",
		Env: "APP_TIME_MACHINE_SETTLE_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 3600),
		Title:       "Time machine settle delay",
		Description: "Seconds to wait after a change before the new state is recorded, so a burst of changes becomes one point.",
	})
	Register(Definition{
		Key: KeyTimeMachineKeepDays, Category: CategoryDeploys, Kind: KindInt, Default: "90",
		Env: "APP_TIME_MACHINE_KEEP_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 3650),
		Title:       "Time machine history",
		Description: "Days to keep recorded points. Pinned points and the newest point are always kept.",
	})
	Register(Definition{
		Key: KeyTimeMachineKeepMax, Category: CategoryDeploys, Kind: KindInt, Default: "500",
		Env: "APP_TIME_MACHINE_KEEP_MAX", Apply: ApplyLive, CheckValue: intRangeCheck(1, 10000),
		Title:       "Time machine point limit",
		Description: "Most recorded points to keep. Pinned points and the newest point are always kept.",
	})
	Register(Definition{
		Key: KeyTimeMachineRetryMax, Category: CategoryDeploys, Kind: KindInt, Default: "900",
		Env: "APP_TIME_MACHINE_RETRY_MAX_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 86400),
		Title:       "Time machine retry limit",
		Description: "Longest pause in seconds between retries after a point could not be recorded.",
	})
}
