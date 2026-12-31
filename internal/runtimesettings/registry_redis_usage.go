package runtimesettings

// Bounds for the Redis and Valkey memory report.
const (
	KeyRedisUsageMaxKeys = "database_viewer.usage_max_keys"
	KeyRedisUsageTimeout = "database_viewer.usage_timeout_seconds"
	KeyRedisUsageTop     = "database_viewer.usage_top"
)

func init() {
	// ref: edf2e3073c5c
	registerLimit(Definition{
		Key: KeyRedisUsageMaxKeys, Category: CategoryObservability, Default: "5000", Env: "APP_DB_USAGE_MAX_KEYS", Apply: ApplyLive,
		Title:       "Memory report: keys sampled",
		Description: "Most keys one Redis or Valkey memory report reads, from 100 to 100000.",
	}, 100, 100000)
	registerLimit(Definition{
		Key: KeyRedisUsageTimeout, Category: CategoryObservability, Default: "15", Env: "APP_DB_USAGE_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Memory report: time limit",
		Description: "Seconds a memory report may sample before it returns what it has, from 1 to 120.",
	}, 1, 120)
	registerLimit(Definition{
		Key: KeyRedisUsageTop, Category: CategoryObservability, Default: "20", Env: "APP_DB_USAGE_TOP", Apply: ApplyLive,
		Title:       "Memory report: rows listed",
		Description: "Rows each list of a memory report holds, from 5 to 200.",
	}, 5, 200)
}
