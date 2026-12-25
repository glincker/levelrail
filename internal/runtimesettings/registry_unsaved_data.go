package runtimesettings

// Files an app writes inside its container, and keeping them in a volume.
const (
	KeyUnsavedStartGrace    = "storage.unsaved_start_grace_seconds"
	KeyUnsavedCacheMinutes  = "storage.unsaved_cache_minutes"
	KeyUnsavedRefreshWait   = "storage.unsaved_refresh_wait_seconds"
	KeyUnsavedCheckEvery    = "storage.unsaved_check_interval_minutes"
	KeyUnsavedAppsPerPass   = "storage.unsaved_apps_per_pass"
	KeyUnsavedIgnoredPaths  = "storage.unsaved_ignored_paths"
	KeyUnsavedVolumeScanMB  = "storage.unsaved_volume_scan_mb"
	KeyUnsavedFreeMarginMB  = "storage.unsaved_free_margin_mb"
	KeyUnsavedStopSeconds   = "storage.unsaved_stop_seconds"
	KeyUnsavedReadyMinutes  = "storage.unsaved_ready_minutes"
	KeyUnsavedPlanMaxSecond = "storage.unsaved_plan_seconds"
)

func init() {
	// ref: 87b5aae21883
	registerLimit(Definition{
		Key: KeyUnsavedStartGrace, Category: CategoryDeploys, Default: "60", Env: "APP_STORAGE_UNSAVED_START_GRACE_SECONDS", Apply: ApplyLive,
		Title:       "Unsaved files: start-up time",
		Description: "Files written this many seconds after a container starts count as start-up output, not as data, from 0 to 3600. SQLite databases always count as data.",
	}, 0, 3600)
	registerLimit(Definition{
		Key: KeyUnsavedCacheMinutes, Category: CategoryDeploys, Default: "15", Env: "APP_STORAGE_UNSAVED_CACHE_MINUTES", Apply: ApplyLive,
		Title:       "Unsaved files: reuse a check for (minutes)",
		Description: "How long one app's result is shown before its container is read again, from 1 to 1440.",
	}, 1, 1440)
	registerLimit(Definition{
		Key: KeyUnsavedRefreshWait, Category: CategoryDeploys, Default: "10", Env: "APP_STORAGE_UNSAVED_REFRESH_WAIT_SECONDS", Apply: ApplyLive,
		Title:       "Unsaved files: wait between two checks (seconds)",
		Description: "Asking for a new check within this time shows the last result instead, from 0 to 3600.",
	}, 0, 3600)
	registerLimit(Definition{
		Key: KeyUnsavedCheckEvery, Category: CategoryDeploys, Default: "360", Env: "APP_STORAGE_UNSAVED_CHECK_INTERVAL_MINUTES", Apply: ApplyLive,
		Title:       "Unsaved files: check all apps every (minutes)",
		Description: "How often the list of all apps is refreshed in the background, one app at a time, up to 10080. 0 turns the background check off.",
	}, 0, 10080)
	registerLimit(Definition{
		Key: KeyUnsavedAppsPerPass, Category: CategoryDeploys, Default: "50", Env: "APP_STORAGE_UNSAVED_APPS_PER_PASS", Apply: ApplyLive,
		Title:       "Unsaved files: apps per background check",
		Description: "Most apps one background check reads, from 1 to 1000. The next check continues with the apps that waited longest.",
	}, 1, 1000)
	Register(Definition{
		Key: KeyUnsavedIgnoredPaths, Category: CategoryDeploys, Kind: KindStringList, Env: "APP_STORAGE_UNSAVED_IGNORED_PATHS", Apply: ApplyLive,
		Default: "/var/lib/apt,/var/lib/dpkg,/var/lib/nginx,/var/lib/systemd", CheckItem: absRootCheck,
		Title:       "Unsaved files: ignored folders",
		Description: "Folders that are never reported as data, on top of temporary, cache and log folders.",
	})
	registerLimit(Definition{
		Key: KeyUnsavedVolumeScanMB, Category: CategoryDeploys, Default: "256", Env: "APP_STORAGE_UNSAVED_VOLUME_SCAN_MB", Apply: ApplyLive,
		Title:       "Unsaved files: read per image volume (MB)",
		Description: "How much of a volume that only the image declares is read to look for data, from 1 to 10240. Past it, sizes are shown as at least.",
	}, 1, 10240)
	registerLimit(Definition{
		Key: KeyUnsavedFreeMarginMB, Category: CategoryDeploys, Default: "1024", Env: "APP_STORAGE_UNSAVED_FREE_MARGIN_MB", Apply: ApplyLive,
		Title:       "Keep files: free space to leave (MB)",
		Description: "Free disk space that must remain after the copy, from 64 to 1048576. The copy needs about twice the size of the files while it runs.",
	}, 64, 1048576)
	registerLimit(Definition{
		Key: KeyUnsavedStopSeconds, Category: CategoryDeploys, Default: "60", Env: "APP_STORAGE_UNSAVED_STOP_SECONDS", Apply: ApplyLive,
		Title:       "Keep files: time to stop (seconds)",
		Description: "How long the app gets to finish its writes before it is stopped for the copy, from 5 to 3600. A longer stop time of the app wins.",
	}, 5, 3600)
	registerLimit(Definition{
		Key: KeyUnsavedReadyMinutes, Category: CategoryDeploys, Default: "10", Env: "APP_STORAGE_UNSAVED_READY_MINUTES", Apply: ApplyLive,
		Title:       "Keep files: wait for the app (minutes)",
		Description: "How long to wait for the app to be ready again after the copy before reporting a problem, from 1 to 120.",
	}, 1, 120)
	registerLimit(Definition{
		Key: KeyUnsavedPlanMaxSecond, Category: CategoryDeploys, Default: "20", Env: "APP_STORAGE_UNSAVED_PLAN_SECONDS", Apply: ApplyLive,
		Title:       "Keep files: time to measure (seconds)",
		Description: "How long a plan may spend measuring the folders, from 5 to 300. Past it, sizes are shown as at least.",
	}, 5, 300)
}
