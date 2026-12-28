package runtimesettings

// KeyRuntimeUpdateMinFreeMB is the free space a Docker Engine update needs.
const KeyRuntimeUpdateMinFreeMB = "nodes.runtime_update_min_free_mb"

func init() {
	// ref: 4ccddbc04a95
	Register(Definition{
		Key: KeyRuntimeUpdateMinFreeMB, Category: CategoryDeploys, Kind: KindInt, Default: "2048",
		Env: "APP_RUNTIME_UPDATE_MIN_FREE_MB", Apply: ApplyLive, CheckValue: intRangeCheck(0, 1<<20),
		Title:       "Docker update free space",
		Description: "Free disk space in MiB required before a Docker Engine update starts.",
	})
}
