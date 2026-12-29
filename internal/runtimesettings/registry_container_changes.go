package runtimesettings

// Bounds for the container changes check.
const (
	KeyContainerChangesMaxEntries = "containers.changes_max_entries"
	KeyContainerChangesMaxStats   = "containers.changes_max_stat_calls"
	KeyContainerChangesTimeout    = "containers.changes_timeout_seconds"
	KeyContainerChangesMaxRaw     = "containers.changes_max_raw_changes"
	KeyContainerChangesCodeRoots  = "containers.changes_code_roots"
	KeyContainerLockdownMinAge    = "containers.lockdown_min_age_minutes"
)

func init() {
	// ref: f1b8136b282f
	registerLimit(Definition{
		Key: KeyContainerChangesMaxEntries, Category: CategorySecurity, Default: "500", Env: "APP_CONTAINER_CHANGES_MAX_ENTRIES", Apply: ApplyLive,
		Title:       "Container changes: listed files",
		Description: "Most changed files listed per container, from 10 to 5000. Flagged files are listed first and counts still cover every change.",
	}, 10, 5000)
	registerLimit(Definition{
		Key: KeyContainerChangesMaxStats, Category: CategorySecurity, Default: "200", Env: "APP_CONTAINER_CHANGES_MAX_STAT_CALLS", Apply: ApplyLive,
		Title:       "Container changes: file checks",
		Description: "Most changed files per container that are checked for the executable bit, from 1 to 5000. Files past the cap are reported as unchecked.",
	}, 1, 5000)
	registerLimit(Definition{
		Key: KeyContainerChangesTimeout, Category: CategorySecurity, Default: "30", Env: "APP_CONTAINER_CHANGES_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Container changes: time limit",
		Description: "How long one container changes request may run, in seconds, from 5 to 300.",
	}, 5, 300)
	registerLimit(Definition{
		Key: KeyContainerChangesMaxRaw, Category: CategorySecurity, Default: "20000", Env: "APP_CONTAINER_CHANGES_MAX_RAW_CHANGES", Apply: ApplyLive,
		Title:       "Container changes: examined changes",
		Description: "Most changed paths examined per container, from 100 to 200000. A larger diff is reported as truncated and incomplete.",
	}, 100, 200000)
	registerLimit(Definition{
		Key: KeyContainerLockdownMinAge, Category: CategorySecurity, Default: "60", Env: "APP_CONTAINER_LOCKDOWN_MIN_AGE_MINUTES", Apply: ApplyLive,
		Title:       "Lock-down suggestion: minimum age",
		Description: "How long a container must have run before writable paths are suggested from its changes, in minutes, from 1 to 43200.",
	}, 1, 43200)
	Register(Definition{
		Key: KeyContainerChangesCodeRoots, Category: CategorySecurity, Kind: KindStringList, Env: "APP_CONTAINER_CHANGES_CODE_ROOTS", Apply: ApplyLive,
		Default: "/app,/code,/opt,/srv,/usr/src/app,/usr/share/nginx/html,/var/www", CheckItem: absRootCheck,
		Title:       "Container changes: code directories",
		Description: "When an image sets no working directory, code files added under these directories, or directly in /, are flagged.",
	})
}
