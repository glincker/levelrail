package runtimesettings

import "time"

// Bounds of the search over an app's deploy logs.
const (
	KeyDeployLogSearchAttempts = "deploy.log_search_attempts"
	KeyDeployLogSearchMatches  = "deploy.log_search_matches"
	KeyDeployLogSearchTimeout  = "deploy.log_search_timeout"
)

func init() {
	registerLimit(Definition{
		Key: KeyDeployLogSearchAttempts, Category: CategoryDeploys, Default: "50", Env: "APP_DEPLOY_LOG_SEARCH_ATTEMPTS", Apply: ApplyLive,
		Title: "Deploy log search: deploys", Description: "How many of the newest deploys of an app one log search reads, from 1 to 500.",
	}, 1, 500)
	registerLimit(Definition{
		Key: KeyDeployLogSearchMatches, Category: CategoryDeploys, Default: "100", Env: "APP_DEPLOY_LOG_SEARCH_MATCHES", Apply: ApplyLive,
		Title: "Deploy log search: matches", Description: "Most matching lines one log search returns, from 1 to 1000.",
	}, 1, 1000)
	Register(Definition{
		Key: KeyDeployLogSearchTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "5s", Env: "APP_DEPLOY_LOG_SEARCH_TIMEOUT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, time.Minute),
		Title:      "Deploy log search: time cap", Description: "How long one log search may run before it returns what it has, from 1s to 1m.",
	})
}
