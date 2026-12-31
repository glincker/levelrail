package runtimesettings

// Caps of one app capacity check.
const (
	KeyLoadCheckRate        = "load_check.max_rate"
	KeyLoadCheckConcurrency = "load_check.max_concurrency"
	KeyLoadCheckDuration    = "load_check.duration_seconds"
)

func init() {
	// ref: 98d5086859ca
	registerLimit(Definition{
		Key: KeyLoadCheckRate, Category: CategoryObservability, Default: "5", Env: "APP_LOAD_CHECK_MAX_RATE", Apply: ApplyLive,
		Title:       "Load check: requests per second",
		Description: "Most requests a second one app capacity check sends, from 1 to 50.",
	}, 1, 50)
	registerLimit(Definition{
		Key: KeyLoadCheckConcurrency, Category: CategoryObservability, Default: "2", Env: "APP_LOAD_CHECK_MAX_CONCURRENCY", Apply: ApplyLive,
		Title:       "Load check: requests at once",
		Description: "Most requests of one app capacity check in flight at once, from 1 to 10.",
	}, 1, 10)
	registerLimit(Definition{
		Key: KeyLoadCheckDuration, Category: CategoryObservability, Default: "10", Env: "APP_LOAD_CHECK_DURATION_SECONDS", Apply: ApplyLive,
		Title:       "Load check: length",
		Description: "Seconds one app capacity check runs, from 1 to 60.",
	}, 1, 60)
}
