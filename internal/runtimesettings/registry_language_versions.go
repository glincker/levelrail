package runtimesettings

// Language and base system versions past end of life.
const (
	KeyLanguageVersionWarnDays      = "language_versions.warn_days"              // #nosec G101 -- setting name, not a secret
	KeyLanguageVersionStaleDays     = "language_versions.stale_after_days"       // #nosec G101 -- setting name, not a secret
	KeyLanguageVersionCacheSeconds  = "language_versions.cache_seconds"          // #nosec G101 -- setting name, not a secret
	KeyLanguageVersionRepoReads     = "language_versions.repo_reads_per_hour"    // #nosec G101 -- setting name, not a secret
	KeyLanguageVersionPulls         = "language_versions.pull_requests_per_hour" // #nosec G101 -- setting name, not a secret
	KeyLanguageVersionListTimeout   = "language_versions.list_timeout_seconds"   // #nosec G101 -- setting name, not a secret
	KeyLanguageVersionListParallel  = "language_versions.list_concurrency"       // #nosec G101 -- setting name, not a secret
	KeyLanguageVersionMaxFailures   = "language_versions.list_max_failures"      // #nosec G101 -- setting name, not a secret
	KeyLanguageVersionFailureCache  = "language_versions.failure_cache_seconds"  // #nosec G101 -- setting name, not a secret
	KeyLanguageVersionCacheMaxBytes = "language_versions.cache_max_bytes"        // #nosec G101 -- setting name, not a secret
)

func init() {
	// ref: 739e872a738f
	Register(Definition{
		Key: KeyLanguageVersionWarnDays, Category: CategorySecurity, Kind: KindInt, Default: "90",
		Env: "APP_LANGUAGE_VERSIONS_WARN_DAYS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 730),
		Title:       "Warn before a language version ends (days)",
		Description: "A version this close to its end of life is shown as ending soon and is not offered as a new version.",
	})
	Register(Definition{
		Key: KeyLanguageVersionStaleDays, Category: CategorySecurity, Kind: KindInt, Default: "180",
		Env: "APP_LANGUAGE_VERSIONS_STALE_AFTER_DAYS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 3650),
		Title:       "Say the end of life dates may be out of date after (days)",
		Description: "The dates ship with this release. Older than this, they are marked as possibly out of date. 0 never marks them.",
	})
	Register(Definition{
		Key: KeyLanguageVersionCacheSeconds, Category: CategorySecurity, Kind: KindInt, Default: "900",
		Env: "APP_LANGUAGE_VERSIONS_CACHE_SECONDS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 86400),
		Title:       "Reuse detected versions for (seconds)",
		Description: "How long versions read from an image or a repository are reused by the list of all apps.",
	})
	Register(Definition{
		Key: KeyLanguageVersionRepoReads, Category: CategorySecurity, Kind: KindInt, Default: "120",
		Env: "APP_LANGUAGE_VERSIONS_REPO_READS_PER_HOUR", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 5000),
		Title:       "Most repository lookups for language versions per hour",
		Description: "Caps reads from your git provider. 0 never reads a repository for this.",
	})
	Register(Definition{
		Key: KeyLanguageVersionPulls, Category: CategorySecurity, Kind: KindInt, Default: "30",
		Env: "APP_LANGUAGE_VERSIONS_PULL_REQUESTS_PER_HOUR", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 500),
		Title:       "Most language version pull requests per hour",
		Description: "Caps pull requests opened for version changes. 0 turns opening them off.",
	})
	Register(Definition{
		Key: KeyLanguageVersionListTimeout, Category: CategorySecurity, Kind: KindInt, Default: "20",
		Env: "APP_LANGUAGE_VERSIONS_LIST_TIMEOUT_SECONDS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 120),
		Title:       "Time limit for listing all apps' language versions (seconds)",
		Description: "Apps not reached in time are listed as not read.",
	})
	Register(Definition{
		Key: KeyLanguageVersionListParallel, Category: CategorySecurity, Kind: KindInt, Default: "4",
		Env: "APP_LANGUAGE_VERSIONS_LIST_CONCURRENCY", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 16),
		Title:       "Apps read at once for the language version list",
		Description: "Caps parallel image and repository reads.",
	})
	Register(Definition{
		Key: KeyLanguageVersionMaxFailures, Category: CategorySecurity, Kind: KindInt, Default: "3",
		Env: "APP_LANGUAGE_VERSIONS_LIST_MAX_FAILURES", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 50),
		Title:       "Stop repository reads after this many failures",
		Description: "The list stops asking the git provider once this many reads have failed.",
	})
	Register(Definition{
		Key: KeyLanguageVersionFailureCache, Category: CategorySecurity, Kind: KindInt, Default: "60",
		Env: "APP_LANGUAGE_VERSIONS_FAILURE_CACHE_SECONDS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 3600),
		Title:       "Wait before retrying a failed repository read (seconds)",
		Description: "A repository that could not be read is not asked again for this long.",
	})
	Register(Definition{
		Key: KeyLanguageVersionCacheMaxBytes, Category: CategorySecurity, Kind: KindInt, Default: "262144",
		Env: "APP_LANGUAGE_VERSIONS_CACHE_MAX_BYTES", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 4194304),
		Title:       "Largest repository read kept in memory (bytes)",
		Description: "Version files of one app above this size are read again each time instead of cached.",
	})
}
