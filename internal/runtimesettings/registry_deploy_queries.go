package runtimesettings

// Per deploy statement comparison.
const (
	KeyDeployQueriesSampleSec     = "databases.deploy_queries_sample_seconds"
	KeyDeployQueriesWindowSec     = "databases.deploy_queries_window_seconds"
	KeyDeployQueriesMinCalls      = "databases.deploy_queries_min_calls"
	KeyDeployQueriesSlowerPercent = "databases.deploy_queries_slower_percent"
	KeyDeployQueriesMinDeltaMs    = "databases.deploy_queries_min_delta_ms"
	KeyDeployQueriesMaxRows       = "databases.deploy_queries_max_statements"
	KeyDeployQueriesKeep          = "databases.deploy_queries_keep"
)

func init() {
	// ref: ef3327da1efb
	num := func(key, def, env, title, desc string, lo, hi int) {
		Register(Definition{Key: key, Category: CategoryDeploys, Kind: KindInt, Default: def, Env: env, Apply: ApplyLive, CheckValue: intRangeCheck(lo, hi), Title: title, Description: desc})
	}
	num(KeyDeployQueriesSampleSec, "10", "APP_DEPLOY_QUERIES_SAMPLE_SECONDS", "Deploy statement check interval", "How often new deploys are looked for to record database statement counters.", 2, 600)
	num(KeyDeployQueriesWindowSec, "300", "APP_DEPLOY_QUERIES_WINDOW_SECONDS", "Deploy statement window", "Longest after a deploy starts that its database counters are still recorded.", 10, 3600)
	num(KeyDeployQueriesMinCalls, "20", "APP_DEPLOY_QUERIES_MIN_CALLS", "Fewest calls to judge", "A statement run fewer times than this is not reported as new or slower.", 1, 1000000)
	num(KeyDeployQueriesSlowerPercent, "150", "APP_DEPLOY_QUERIES_SLOWER_PERCENT", "Slower after a deploy", "Mean time as a percent of the earlier mean from which a statement counts as slower.", 101, 100000)
	num(KeyDeployQueriesMinDeltaMs, "5", "APP_DEPLOY_QUERIES_MIN_DELTA_MS", "Smallest slowdown", "Added mean milliseconds below which a statement is not reported as slower.", 0, 600000)
	num(KeyDeployQueriesMaxRows, "2000", "APP_DEPLOY_QUERIES_MAX_STATEMENTS", "Statements recorded", "Most statements recorded per database and deploy.", 100, 20000)
	num(KeyDeployQueriesKeep, "20", "APP_DEPLOY_QUERIES_KEEP", "Deploys compared", "How many deploys per app and database keep their counters.", 1, 500)
}
