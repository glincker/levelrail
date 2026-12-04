package runtimesettings

// KeyBuildMaxWaitSeconds bounds how long a build or image pull may wait on host pressure.
const KeyBuildMaxWaitSeconds = "build.max_wait_seconds"

func init() {
	// ref: aad1c7317936
	registerLimit(Definition{
		Key: KeyBuildMaxWaitSeconds, Category: CategoryDeploys, Default: "1800", Env: "APP_BUILD_MAX_WAIT_SECONDS", Apply: ApplyLive,
		Title:       "Maximum wait before a build starts",
		Description: "Seconds a build or image pull may wait on host pressure before it fails with the reason. A wait for a busy build slot may last this plus twice the build timeout, and a paused build queue never counts. 0 waits without limit; a change applies to the next wait.",
	}, 0, 86400)
}
