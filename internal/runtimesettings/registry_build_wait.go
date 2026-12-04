package runtimesettings

// KeyBuildMaxWaitSeconds bounds how long a build or image pull may wait before it starts.
const KeyBuildMaxWaitSeconds = "build.max_wait_seconds"

func init() {
	// ref: aad1c7317936
	registerLimit(Definition{
		Key: KeyBuildMaxWaitSeconds, Category: CategoryDeploys, Default: "1800", Env: "APP_BUILD_MAX_WAIT_SECONDS", Apply: ApplyLive,
		Title:       "Maximum wait before a build starts",
		Description: "Seconds a build or image pull may wait on host pressure, a paused build queue or a busy build slot before it fails with the reason. The build timeout starts only after this wait. 0 waits without limit; a change applies to the next wait.",
	}, 0, 86400)
}
