package runtimesettings

// KeyDatabaseChartCacheSeconds is how long a dashboard query widget reuses a result.
const KeyDatabaseChartCacheSeconds = "database_viewer.chart_cache_seconds"

func init() {
	// ref: 3a97a8c91132
	Register(Definition{
		Key: KeyDatabaseChartCacheSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "60",
		Env: "APP_DATABASE_CHART_CACHE_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(5, 86400),
		Title:       "Query chart cache (seconds)",
		Description: "A dashboard chart of a saved query runs it at most once in this time.",
	})
}
