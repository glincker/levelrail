package runtimesettings

const (
	// KeyGitWebhookSilentGraceHours is how long a connected source may go without a delivery; 0 turns the item off.
	KeyGitWebhookSilentGraceHours = "git.webhook_silent_grace_hours"
	// KeyRedisMemoryWarnPercent is the share of maxmemory that raises an item; 0 turns it off.
	KeyRedisMemoryWarnPercent = "databases.redis_memory_warn_percent"
	// KeyRedisMemoryStaleSeconds is how old a memory sample may be and still count.
	KeyRedisMemoryStaleSeconds = "databases.redis_memory_stale_seconds"
)

func init() {
	// ref: 5ad48739fafd
	Register(Definition{
		Key: KeyGitWebhookSilentGraceHours, Category: CategoryDeploys, Kind: KindInt, Default: "24",
		Env: "APP_GIT_WEBHOOK_SILENT_GRACE_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 720),
		Title: "Silent webhook grace (hours)", Description: "A connected git source with no webhook delivery after this many hours is listed under needs attention. 0 turns it off.",
	})
	Register(Definition{
		Key: KeyRedisMemoryWarnPercent, Category: CategoryObservability, Kind: KindInt, Default: "90",
		Env: "APP_DB_REDIS_MEMORY_WARN_PERCENT", Apply: ApplyLive, CheckValue: intRangeCheck(0, 100),
		Title: "Redis memory warning (percent)", Description: "A Redis compatible database using at least this share of maxmemory is listed under needs attention. 0 turns it off.",
	})
	Register(Definition{
		Key: KeyRedisMemoryStaleSeconds, Category: CategoryObservability, Kind: KindInt, Default: "600",
		Env: "APP_DB_REDIS_MEMORY_STALE_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(60, 86400),
		Title: "Redis memory sample age (seconds)", Description: "Memory samples older than this are ignored.",
	})
}
