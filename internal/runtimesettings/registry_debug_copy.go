package runtimesettings

// Limits of debug copies (apps debug, POST /api/v1/apps/{name}/debug-copies).
const (
	KeyDebugCopyDefaultTTLSeconds = "debug_copy.default_ttl_seconds"
	KeyDebugCopyMaxTTLSeconds     = "debug_copy.max_ttl_seconds"
	KeyDebugCopyMaxPerApp         = "debug_copy.max_per_app"
	KeyDebugCopyMemoryLimitMB     = "debug_copy.memory_limit_mb"
	KeyDebugCopyCPULimitMillis    = "debug_copy.cpu_limit_millis"
	KeyDebugCopySweepIntervalSecs = "debug_copy.sweep_interval_seconds"
)

func init() {
	Register(Definition{
		Key: KeyDebugCopyDefaultTTLSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "1800",
		Env: "APP_DEBUG_COPY_DEFAULT_TTL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(60, 86400),
		Title:       "Debug copies: default lifetime",
		Description: "Lifetime in seconds of a debug copy when the request names none. Capped by the maximum lifetime.",
	})
	Register(Definition{
		Key: KeyDebugCopyMaxTTLSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "14400",
		Env: "APP_DEBUG_COPY_MAX_TTL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(60, 86400),
		Title:       "Debug copies: maximum lifetime",
		Description: "The longest a debug copy may live, in seconds. A longer request is lowered to this value.",
	})
	Register(Definition{
		Key: KeyDebugCopyMaxPerApp, Category: CategoryDeploys, Kind: KindInt, Default: "2",
		Env: "APP_DEBUG_COPY_MAX_PER_APP", Apply: ApplyLive, CheckValue: intRangeCheck(1, 20),
		Title:       "Debug copies per app at once",
		Description: "How many debug copies of one app may exist at the same time. A new copy past the cap is refused with 429.",
	})
	Register(Definition{
		Key: KeyDebugCopyMemoryLimitMB, Category: CategoryDeploys, Kind: KindInt, Default: "512",
		Env: "APP_DEBUG_COPY_MEMORY_LIMIT_MB", Apply: ApplyLive, CheckValue: intRangeCheck(16, 1<<20),
		Title:       "Debug copy memory limit",
		Description: "Memory limit in MB of a debug copy. A lower limit set on the app wins.",
	})
	Register(Definition{
		Key: KeyDebugCopyCPULimitMillis, Category: CategoryDeploys, Kind: KindInt, Default: "1000",
		Env: "APP_DEBUG_COPY_CPU_LIMIT_MILLIS", Apply: ApplyLive, CheckValue: intRangeCheck(10, 1<<20),
		Title:       "Debug copy CPU limit",
		Description: "CPU limit of a debug copy in thousandths of a core (1000 is one core). A lower limit set on the app wins.",
	})
	Register(Definition{
		Key: KeyDebugCopySweepIntervalSecs, Category: CategoryDeploys, Kind: KindInt, Default: "30",
		Env: "APP_DEBUG_COPY_SWEEP_INTERVAL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(5, 3600),
		Title:       "Debug copies: cleanup interval",
		Description: "How often in seconds expired debug copies are removed. The check only runs while a copy exists.",
	})
}
