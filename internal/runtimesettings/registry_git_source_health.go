package runtimesettings

// KeyGitSourceHealthCache is how long one repository lookup of the source health check is reused.
const KeyGitSourceHealthCache = "git.source_health_cache"

func init() {
	// ref: 216a375a1b86
	Register(Definition{
		Key: KeyGitSourceHealthCache, Category: CategoryDeploys, Kind: KindDuration, Default: "5m",
		Env: "APP_GIT_SOURCE_HEALTH_CACHE", Apply: ApplyLive,
		Title:       "Git source health cache",
		Description: "How long the answer of one repository lookup is reused by the git source health check.",
	})
}
