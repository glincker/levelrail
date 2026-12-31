package runtimesettings

// KeyBuildContextWarnMB is the build context size above which the build log suggests a .dockerignore.
const KeyBuildContextWarnMB = "build.context_warn_mb"

func init() {
	registerLimit(Definition{
		Key: KeyBuildContextWarnMB, Category: CategoryDeploys, Default: "200", Env: "APP_BUILD_CONTEXT_WARN_MB", Apply: ApplyLive,
		Title:       "Build context warning",
		Description: "The build log suggests a .dockerignore when the build context is larger than this many MiB, from 0 to 1048576. 0 turns the warning off.",
	}, 0, 1048576)
}
