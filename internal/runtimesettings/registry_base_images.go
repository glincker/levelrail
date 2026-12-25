package runtimesettings

// Base image checks for Dockerfile builds. Hours 0 turns checking off.
const (
	KeyBaseImageCheckHours       = "base_images.check_hours"         // #nosec G101 -- setting name, not a secret
	KeyBaseImageMaxChecksPerPass = "base_images.max_checks_per_pass" // #nosec G101 -- setting name, not a secret
	KeyBaseImageMaxScansPerPass  = "base_images.max_scans_per_pass"  // #nosec G101 -- setting name, not a secret
	KeyBaseImageRecheckSeconds   = "base_images.recheck_seconds"     // #nosec G101 -- setting name, not a secret

	KeyBaseImageAutoMaxPerHour   = "base_images.auto_rebuild_max_per_hour"   // #nosec G101 -- setting name, not a secret
	KeyBaseImageAutoGapHours     = "base_images.auto_rebuild_gap_hours"      // #nosec G101 -- setting name, not a secret
	KeyBaseImageAutoCheckMinutes = "base_images.auto_rebuild_health_minutes" // #nosec G101 -- setting name, not a secret
)

func init() {
	// ref: e68dd086a445
	Register(Definition{
		Key: KeyBaseImageCheckHours, Category: CategorySecurity, Kind: KindInt, Default: "24",
		Env: "APP_BASE_IMAGE_CHECK_HOURS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 720),
		Title:       "Check base images every (hours)",
		Description: "0 keeps it off. Otherwise the tag of each base image a Dockerfile build used is compared with the registry about this often, without stored credentials. A change only offers a rebuild; nothing is rebuilt on its own unless an app opted in to automatic security rebuilds.",
	})
	Register(Definition{
		Key: KeyBaseImageMaxChecksPerPass, Category: CategorySecurity, Kind: KindInt, Default: "20",
		Env: "APP_BASE_IMAGE_MAX_CHECKS_PER_PASS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 200),
		Title:       "Most base image lookups per pass",
		Description: "Caps registry requests in one hourly pass, so many apps are spread over several passes.",
	})
	Register(Definition{
		Key: KeyBaseImageMaxScansPerPass, Category: CategorySecurity, Kind: KindInt, Default: "2",
		Env: "APP_BASE_IMAGE_MAX_SCANS_PER_PASS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 20),
		Title:       "Most base image comparisons per pass",
		Description: "When a base image moved and scanning is on for the app, both versions are scanned to see whether the new one has fewer findings. 0 never scans, so updates are not labelled as security fixes.",
	})
	Register(Definition{
		Key: KeyBaseImageRecheckSeconds, Category: CategorySecurity, Kind: KindInt, Default: "60",
		Env: "APP_BASE_IMAGE_RECHECK_SECONDS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 3600),
		Title:       "Shortest gap between manual checks (seconds)",
		Description: "A manual check reuses a result newer than this, to spare registry rate limits.",
	})
	Register(Definition{
		Key: KeyBaseImageAutoMaxPerHour, Category: CategorySecurity, Kind: KindInt, Default: "2",
		Env: "APP_BASE_IMAGE_AUTO_REBUILD_MAX_PER_HOUR", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 50),
		Title:       "Most automatic security rebuilds per hour",
		Description: "Caps how many opted-in apps are rebuilt on a fixed base image in any hour, across the instance. 0 starts none.",
	})
	Register(Definition{
		Key: KeyBaseImageAutoGapHours, Category: CategorySecurity, Kind: KindInt, Default: "20",
		Env: "APP_BASE_IMAGE_AUTO_REBUILD_GAP_HOURS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 720),
		Title:       "Shortest gap between automatic rebuilds of one app (hours)",
		Description: "An app is not rebuilt automatically again until this long after its last automatic rebuild started. Under 24 lets a daily update window be used every day.",
	})
	Register(Definition{
		Key: KeyBaseImageAutoCheckMinutes, Category: CategorySecurity, Kind: KindInt, Default: "10",
		Env: "APP_BASE_IMAGE_AUTO_REBUILD_HEALTH_MINUTES", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 240),
		Title:       "Health check after an automatic rebuild (minutes)",
		Description: "The rebuilt release must be serving and healthy at the end of this time, or the previous release is restored.",
	})
}
