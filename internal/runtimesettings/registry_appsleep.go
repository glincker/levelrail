package runtimesettings

import "time"

// Limits for requests held while a sleeping app wakes.
const (
	KeyAppSleepMaxWaiters      = "appsleep.max_waiters"
	KeyAppSleepWakeWaitSeconds = "appsleep.wake_wait_seconds" //nolint:gosec // setting key, not a credential
	KeySleepStack              = "sleep.stack"
	// KeyAppSleepUsageWindowMinutes is how far back use is averaged before a sleep.
	KeyAppSleepUsageWindowMinutes = "appsleep.usage_window_minutes"
	KeySleepSchedulesEnabled      = "sleep.schedules.enabled"
	KeySleepSchedulesGrace        = "sleep.schedules.grace_minutes"
	KeySleepBulkMaxTargets        = "sleep.bulk.max_targets"
	KeySleepBulkReadyWait         = "sleep.bulk.ready_wait_seconds"
	KeyAppSleepRouteWait          = "appsleep.route_wait"
)

func init() {
	Register(Definition{
		Key: KeyAppSleepRouteWait, Category: CategoryDeploys, Kind: KindDuration, Default: "10s",
		Env: "APP_SLEEP_ROUTE_WAIT", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 2*time.Minute),
		Title:       "Wait for the wake route before a sleep",
		Description: "Longest a sleep waits for the ingress to serve the wake route before it stops the app anyway. 0s does not wait.",
	})
	Register(Definition{
		Key: KeySleepSchedulesEnabled, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Env: "APP_SLEEP_SCHEDULES", Apply: ApplyLive,
		Title:       "Run sleep schedules",
		Description: "Off, stored sleep and wake schedules do not run.",
	})
	Register(Definition{
		Key: KeySleepSchedulesGrace, Category: CategoryDeploys, Kind: KindInt, Default: "60",
		Env: "APP_SLEEP_SCHEDULE_GRACE_MINUTES", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1440),
		Title:       "Late sleep schedule window",
		Description: "Minutes a missed schedule time may still run after, for example after a restart.",
	})
	Register(Definition{
		Key: KeySleepBulkMaxTargets, Category: CategoryDeploys, Kind: KindInt, Default: "50",
		Env: "APP_SLEEP_BULK_MAX_TARGETS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 500),
		Title:       "Apps and databases per bulk sleep or wake",
		Description: "The most apps and databases one bulk sleep, wake or schedule may name.",
	})
	Register(Definition{
		Key: KeySleepBulkReadyWait, Category: CategoryDeploys, Kind: KindInt, Default: "120",
		Env: "APP_SLEEP_BULK_READY_WAIT_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 900),
		Title:       "Wait for databases during a bulk wake",
		Description: "Seconds a bulk wake waits for woken databases to be ready before it skips the apps that use them.",
	})
	Register(Definition{
		Key: KeyAppSleepUsageWindowMinutes, Category: CategoryDeploys, Kind: KindInt, Default: "5",
		Env: "APP_SLEEP_USAGE_WINDOW_MINUTES", Apply: ApplyLive, CheckValue: intRangeCheck(1, 60),
		Title:       "Usage measured before a sleep",
		Description: "Minutes of memory and CPU samples averaged just before an app sleeps. Savings are this measured use times the time asleep.",
	})
	Register(Definition{
		Key: KeyAppSleepMaxWaiters, Category: CategoryDeploys, Kind: KindInt, Default: "200",
		Env: "APP_SLEEP_MAX_WAITERS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100000),
		Title:       "Requests held per waking app",
		Description: "How many requests may wait at once for one app to wake. A request past the limit is answered 503 with a Retry-After header instead of being held.",
	})
	Register(Definition{
		Key: KeyAppSleepWakeWaitSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "0",
		Env: "APP_SLEEP_WAKE_WAIT_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 3600),
		Title:       "Longest hold while an app wakes",
		Description: "Seconds a held request waits for the app before it gets 503 with Retry-After. 0 uses the window learned from the app's own wake history.",
	})
	Register(Definition{
		Key: KeySleepStack, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Env: "APP_SLEEP_STACK", Apply: ApplyLive,
		Title:       "Sleep multi-service apps as one stack",
		Description: "On, the services of one multi-service app sleep and wake as a unit, with one idle clock. Only apps with sleep enabled are affected. Installs that already used sleep before upgrading start with it off. Applies on the next sleep check.",
	})
}
