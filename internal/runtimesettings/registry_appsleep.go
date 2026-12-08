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
	KeyAppSleepPageHoldBudget     = "appsleep.page_hold_budget"
	KeyAppSleepPageMaxWaiters     = "appsleep.page_max_waiters"
	KeyAppSleepNapReclaim         = "appsleep.nap_reclaim"
	KeyAppSleepNapReclaimChunkMB  = "appsleep.nap_reclaim_chunk_mb"
	KeyAppSleepNapWakeEnvRetry    = "appsleep.nap_wake_env_retry" //nolint:gosec // setting key, not a credential
	KeyAppSleepNeverMaxWaiters    = "appsleep.never_max_waiters"
)

func init() {
	Register(Definition{
		Key: KeyAppSleepNapReclaimChunkMB, Category: CategoryDeploys, Kind: KindInt, Default: "64",
		Env: "APP_SLEEP_NAP_RECLAIM_CHUNK_MB", Apply: ApplyLive, CheckValue: intRangeCheck(1, 4096),
		Title:       "Memory released per step during a nap",
		Description: "Megabytes asked back in one step. Between steps a woken app stops the release.",
	})
	Register(Definition{
		Key: KeyAppSleepNapWakeEnvRetry, Category: CategoryDeploys, Kind: KindDuration, Default: "1m",
		Env: "APP_SLEEP_NAP_WAKE_ENV_RETRY", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 30*time.Minute),
		Title:       "Retry a napped wake before replacing it",
		Description: "How long a wake keeps retrying when variables or secrets cannot be read, before the paused containers are replaced.",
	})
	Register(Definition{
		Key: KeyAppSleepNeverMaxWaiters, Category: CategoryDeploys, Kind: KindInt, Default: "20",
		Env: "APP_SLEEP_NEVER_MAX_WAITERS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 10000),
		Title:       "Other requests held with the waking screen off",
		Description: "With the waking screen set to never, how many requests that are not browser page loads may wait at once for one app. They wait at most the page hold budget.",
	})
	Register(Definition{
		Key: KeyAppSleepNapReclaim, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Env: "APP_SLEEP_NAP_RECLAIM", Apply: ApplyLive,
		Title:       "Release memory while apps nap",
		Description: "After a nap pause, move the app's memory to swap. Needs swap, cgroup v2 and write access to it on the control plane's own host; otherwise the app keeps its memory. Applies to the next nap.",
	})
	Register(Definition{
		Key: KeyAppSleepPageHoldBudget, Category: CategoryDeploys, Kind: KindDuration, Default: "15s",
		Env: "APP_SLEEP_PAGE_HOLD_BUDGET", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 2*time.Minute),
		Title:       "Longest a page load waits for a wake",
		Description: "A browser page load waits only if the app's past wakes fit this time, and never longer. Otherwise the visitor gets the waking page.",
	})
	Register(Definition{
		Key: KeyAppSleepPageMaxWaiters, Category: CategoryDeploys, Kind: KindInt, Default: "20",
		Env: "APP_SLEEP_PAGE_MAX_WAITERS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 10000),
		Title:       "Page loads held per waking app",
		Description: "How many browser page loads may wait at once for one app to wake. A page load past the limit gets the waking page.",
	})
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
		Description: "How many requests may wait at once for one app to wake, for apps in function mode, and for browser page loads with the waking screen set to never. A request past the limit is answered 503 with a Retry-After header instead of being held.",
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
