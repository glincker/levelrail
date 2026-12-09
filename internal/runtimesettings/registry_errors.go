package runtimesettings

// Keys for the error tracking event-ID dedup window and source map storage.
const (
	KeyErrorsDedupHours        = "errors.dedup_hours"
	KeyErrorsDedupMax          = "errors.dedup_max"
	KeyErrorsSourceMapMaxBytes = "errors.sourcemap_max_bytes"
	KeyErrorsSourceMapReleases = "errors.sourcemap_releases"
	KeyErrorsSourceMapAppBytes = "errors.sourcemap_app_max_bytes"
	KeyErrorsSourceMapFiles    = "errors.sourcemap_files"
)

func init() {
	registerLimit(Definition{
		Key: KeyErrorsDedupHours, Category: CategoryObservability, Default: "168", Env: "APP_ERROR_DEDUP_HOURS", Apply: ApplyLive,
		Title:       "Error events: dedup window",
		Description: "Hours an error event ID is remembered so a retried envelope is counted once. From 1 to 8760.",
	}, 1, 8760)
	registerLimit(Definition{
		Key: KeyErrorsDedupMax, Category: CategoryObservability, Default: "50000", Env: "APP_ERROR_DEDUP_MAX", Apply: ApplyLive,
		Title:       "Error events: dedup memory",
		Description: "Most event IDs remembered per app for dedup. From 1000 to 5000000. The oldest are dropped first.",
	}, 1000, 5_000_000)
	registerLimit(Definition{
		Key: KeyErrorsSourceMapMaxBytes, Category: CategoryObservability, Default: "20971520", Env: "APP_ERROR_SOURCEMAP_MAX_BYTES", Apply: ApplyLive,
		Title:       "Source maps: largest file",
		Description: "Largest source map upload accepted, in bytes. From 1024 to 104857600.",
	}, 1024, 100<<20)
	registerLimit(Definition{
		Key: KeyErrorsSourceMapReleases, Category: CategoryObservability, Default: "10", Env: "APP_ERROR_SOURCEMAP_RELEASES", Apply: ApplyLive,
		Title:       "Source maps: releases kept",
		Description: "Releases with source maps kept per app. From 1 to 500. The oldest are removed on the next upload.",
	}, 1, 500)
	registerLimit(Definition{
		Key: KeyErrorsSourceMapAppBytes, Category: CategoryObservability, Default: "268435456", Env: "APP_ERROR_SOURCEMAP_APP_MAX_BYTES", Apply: ApplyLive,
		Title:       "Source maps: space per app",
		Description: "Most bytes of source maps one app may keep. From 1048576 to 2147483647. The oldest releases are removed first.",
	}, 1<<20, 1<<31-1)
	registerLimit(Definition{
		Key: KeyErrorsSourceMapFiles, Category: CategoryObservability, Default: "500", Env: "APP_ERROR_SOURCEMAP_FILES", Apply: ApplyLive,
		Title:       "Source maps: files per release",
		Description: "Most source map files one release may hold. From 1 to 10000.",
	}, 1, 10000)
}
