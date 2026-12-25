package runtimesettings

import "time"

// Platform defaults for app probes and crash restarts. An app's own health
// block wins; the restart keys keep their old env names as the seed.
const (
	KeyHealthReadyBudget       = "health.ready_budget"
	KeyHealthLivenessInterval  = "health.liveness_interval"
	KeyHealthLivenessFailures  = "health.liveness_failures"
	KeyHealthStartupInterval   = "health.startup_interval"
	KeyHealthStartupFailures   = "health.startup_failures"
	KeyHealthMissingFileErrors = "health.missing_file_errors"
	KeyRestartBackoffBase      = "restart.backoff_base"
	KeyRestartBackoffMax       = "restart.backoff_max"
	KeyRestartQuarantineAfter  = "restart.quarantine_after"
	KeyRestartQuarantineWin    = "restart.quarantine_window"
)

func init() {
	// ref: 108605c0fa4e
	Register(Definition{
		Key: KeyHealthReadyBudget, Category: CategoryDeploys, Kind: KindDuration, Default: "1m",
		Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 24*time.Hour),
		Title:       "Default ready budget",
		Description: "How long a fresh container may take to pass its readiness probe before the deploy is marked failed, from 1s to 24h. An app's own health.readyTimeout wins. Read on every pass, so a change applies to the next wait.",
	})
	Register(Definition{
		Key: KeyHealthLivenessInterval, Category: CategoryDeploys, Kind: KindDuration, Default: "30s",
		Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, time.Hour),
		Title:       "Default liveness interval",
		Description: "How often a liveness probe runs when the app's probe sets no interval, from 1s to 1h. It cannot run more often than the reconcile loop. Read on every pass.",
	})
	Register(Definition{
		Key: KeyHealthLivenessFailures, Category: CategoryDeploys, Kind: KindInt, Default: "3",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "Default liveness failures",
		Description: "Consecutive failed liveness probes before the container is restarted, when the app's probe sets no failure count, from 1 to 1000. Read on every pass.",
	})
	Register(Definition{
		Key: KeyHealthStartupInterval, Category: CategoryDeploys, Kind: KindDuration, Default: "5s",
		Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, time.Hour),
		Title:       "Default startup probe interval",
		Description: "How often a startup probe runs when the app's probe sets no interval, from 1s to 1h. Read on every pass.",
	})
	Register(Definition{
		Key: KeyHealthStartupFailures, Category: CategoryDeploys, Kind: KindInt, Default: "30",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 10000),
		Title:       "Default startup probe failures",
		Description: "Failed startup probes before a slow starter is restarted, when the app's probe sets no failure count, from 1 to 10000. Interval times failures is the start budget. Read on every pass.",
	})
	Register(Definition{
		Key: KeyHealthMissingFileErrors, Category: CategoryDeploys, Kind: KindInt, Default: "50",
		Apply: ApplyLive, CheckValue: intRangeCheck(0, 100000),
		Title:       "Missing file errors before degraded",
		Description: "How many log errors about a requested file that does not exist (a web server's 404) within 10 minutes mark an app degraded, from 0 (never) to 100000. Any other error line counts at once. Read on every check.",
	})
	Register(Definition{
		Key: KeyRestartBackoffBase, Category: CategoryDeploys, Kind: KindDuration, Default: "5s",
		Env: "APP_RESTART_BACKOFF_BASE", Apply: ApplyLive, CheckValue: durationRangeCheck(0, time.Hour),
		Title:       "Crash restart backoff base",
		Description: "Delay before the first restart of a container that keeps exiting or failing liveness, doubled per restart up to the max, from 0 (backoff and quarantine off) to 1h. Read on every restart.",
	})
	Register(Definition{
		Key: KeyRestartBackoffMax, Category: CategoryDeploys, Kind: KindDuration, Default: "2m",
		Env: "APP_RESTART_BACKOFF_MAX", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 24*time.Hour),
		Title:       "Crash restart backoff max",
		Description: "Longest delay between restarts of a crash-looping container, from 0 to 24h. Read on every restart.",
	})
	Register(Definition{
		Key: KeyRestartQuarantineAfter, Category: CategoryDeploys, Kind: KindInt, Default: "8",
		Env: "APP_RESTART_QUARANTINE_AFTER", Apply: ApplyLive, CheckValue: intRangeCheck(0, 1000),
		Title:       "Crash loop quarantine count",
		Description: "Consecutive restarts (crash, liveness or Docker policy) after which a container is held and no longer restarted until resumed, from 0 (never hold) to 1000. Read on every restart.",
	})
	Register(Definition{
		Key: KeyRestartQuarantineWin, Category: CategoryDeploys, Kind: KindDuration, Default: "10m",
		Env: "APP_RESTART_QUARANTINE_WINDOW", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 24*time.Hour),
		Title:       "Docker restart quarantine window",
		Description: "How far back restarts done by Docker's own restart policy count toward the quarantine count, from 0 (ignore them) to 24h. Read on every pass.",
	})
}
