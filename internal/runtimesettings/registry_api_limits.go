package runtimesettings

// Registered keys for API limits that used to be env-only.
const (
	KeyAppsMetricsMax                = "api.apps_metrics_max"
	KeyLogExportMaxLines             = "logs.export_max_lines"
	KeyLogMaxLiveSubscribers         = "logs.max_live_subscribers"
	KeyStackHistoryLimit             = "stacks.history_limit"
	KeyStackRevisionKeep             = "stacks.revision_keep"
	KeyMaxTagsPerApp                 = "tags.max_per_app"
	KeyMaxTagsPerResource            = "tags.max_per_resource"
	KeyFixitMaxPerHour               = "fixit.max_per_hour"
	KeyFixitAutoMaxTargets           = "fixit.auto_max_targets"
	KeyFixitAutoMaxReclaimGB         = "fixit.auto_max_reclaim_gb"
	KeyDeployApprovalClaimTimeoutSec = "deploy.approval_claim_timeout_seconds"
	KeyApproveDigestCheckTimeoutSec  = "deploy.approve_digest_check_timeout_seconds"
	KeyGitAccessCacheTTL             = "git.access_cache_ttl_seconds"
	KeyGitAccessNamesMax             = "git.access_names_max"
	KeyExternalProbeConcurrency      = "databases.external_probe_concurrency"
	KeyStatusBucketCacheSeconds      = "api.status_bucket_cache_seconds"
	KeyAPIListMaxLimit               = "api.list_max_limit"
	KeyExpensiveMaxInflight          = "api.expensive_max_inflight"
	KeyExpensiveQueue                = "api.expensive_queue"
	KeyExpensiveWaitMS               = "api.expensive_wait_ms"
)

func init() {
	registerLimit(Definition{
		Key: KeyAPIListMaxLimit, Category: CategoryObservability, Default: "500", Apply: ApplyLive,
		Title:       "List page ceiling",
		Description: "Most rows one list request may return per page, however large a limit the caller asks for. Routes with a smaller cap of their own keep it. From 50 to 5000. The next request uses a changed value.",
	}, 50, 5000)
	registerLimit(Definition{
		Key: KeyExpensiveMaxInflight, Category: CategoryObservability, Default: "16", Apply: ApplyLive,
		Title:       "Heavy reads at once",
		Description: "Most summary and list reads that fan out to Docker or telemetry that run at the same time. The rest wait in a short queue. From 1 to 1000.",
	}, 1, 1000)
	registerLimit(Definition{
		Key: KeyExpensiveQueue, Category: CategoryObservability, Default: "64", Apply: ApplyLive,
		Title:       "Heavy reads queue length",
		Description: "How many heavy reads may wait for a slot; past this the answer is 429 with Retry-After and the code overloaded. From 1 to 10000.",
	}, 1, 10000)
	registerLimit(Definition{
		Key: KeyExpensiveWaitMS, Category: CategoryObservability, Default: "2000", Apply: ApplyLive,
		Title:       "Heavy reads max wait",
		Description: "Milliseconds a queued heavy read waits for a slot before it gets 429 with Retry-After. From 100 to 30000.",
	}, 100, 30000)
	registerLimit(Definition{
		Key: KeyStatusBucketCacheSeconds, Category: CategoryObservability, Default: "5", Apply: ApplyLive,
		Title:       "App status count cache",
		Description: "Seconds the per-app status buckets behind the dashboard tiles and the failing filter are reused for callers who see the same apps. 0 turns the cache off. From 0 to 60.",
	}, 0, 60)
	registerLimit(Definition{
		Key: KeyExternalProbeConcurrency, Category: CategorySecurity, Default: "2", Env: "APP_EXTERNAL_DB_PROBE_CONCURRENCY", Apply: ApplyLive,
		Title:       "Database connection tests at once",
		Description: "Most connection tests one user or token may run at the same time when testing or saving an external database; one more gets a 429. From 1 to 20. The next test uses a changed value.",
	}, 1, 20)
	registerLimit(Definition{
		Key: KeyAppsMetricsMax, Category: CategoryObservability, Default: "200", Env: "APP_APPS_METRICS_MAX", Apply: ApplyLive,
		Title:       "Apps metrics batch size",
		Description: "Most apps one batch metrics request returns; the rest are left out. From 1 to 5000. The next request uses a changed value.",
	}, 1, 5000)
	registerLimit(Definition{
		Key: KeyLogMaxLiveSubscribers, Category: CategoryObservability, Default: "64", Env: "APP_LOG_MAX_LIVE_SUBSCRIBERS", Apply: ApplyLive,
		Title:       "Live log stream cap",
		Description: "Most live log streams open at once across all apps; one more gets a 429 with Retry-After. From 1 to 10000. A changed value applies to the next stream.",
	}, 1, 10000)
	registerLimit(Definition{
		Key: KeyLogExportMaxLines, Category: CategoryObservability, Default: "5000", Env: "APP_LOG_EXPORT_MAX_LINES", Apply: ApplyLive,
		Title:       "Log download line cap",
		Description: "Most log lines one log download returns, newest kept. From 100 to 1000000. The next download uses a changed value.",
	}, 100, 1_000_000)
	registerLimit(Definition{
		Key: KeyStackHistoryLimit, Category: CategoryDeploys, Default: "50", Env: "APP_STACK_HISTORY_LIMIT", Apply: ApplyLive,
		Title:       "Stack revision history",
		Description: "Most stack revisions listed per stack. From 1 to 1000. The next request uses a changed value.",
	}, 1, 1000)
	registerLimit(Definition{
		Key: KeyStackRevisionKeep, Category: CategoryDeploys, Default: "20", Env: "APP_STACK_REVISION_KEEP", Apply: ApplyLive,
		Title:       "Stack revisions kept",
		Description: "Most finished stack revisions stored per stack for rollback; older failed or superseded ones are deleted after the next apply. The pinned revision and unfinished ones are never deleted. From 2 to 1000.",
	}, 2, 1000)
	registerLimit(Definition{
		Key: KeyMaxTagsPerApp, Category: CategoryDeploys, Default: "20", Env: "APP_MAX_TAGS_PER_APP", Apply: ApplyLive,
		Title:       "Tags per app",
		Description: "Most tags one app may carry. From 1 to 500. Tags already attached are kept when the value is lowered.",
	}, 1, 500)
	registerLimit(Definition{
		Key: KeyMaxTagsPerResource, Category: CategoryDeploys, Default: "20", Env: "APP_MAX_TAGS_PER_RESOURCE", Apply: ApplyLive,
		Title:       "Tags per resource",
		Description: "Most tags one database, node, domain, bucket or network may carry. From 1 to 500. A resource already over the cap keeps its tags but cannot gain more.",
	}, 1, 500)
	registerLimit(Definition{
		Key: KeyFixitMaxPerHour, Category: CategorySecurity, Default: "0", Env: "APP_FIXIT_MAX_PER_HOUR", Apply: ApplyRestart,
		Title:       "Fix-it applies per hour",
		Description: "Most times one fix may be applied per hour. 0 keeps the built-in cap. Read when the fix engine starts, so a change needs a restart.",
	}, 0, 1000)
	registerLimit(Definition{
		Key: KeyFixitAutoMaxTargets, Category: CategorySecurity, Default: "25", Env: "APP_FIXIT_AUTO_MAX_TARGETS", Apply: ApplyLive,
		Title:       "Automatic fix target limit",
		Description: "Most things one fix may change without a click. A larger set is refused and reported. From 1 to 1000.",
	}, 1, 1000)
	registerLimit(Definition{
		Key: KeyFixitAutoMaxReclaimGB, Category: CategorySecurity, Default: "50", Env: "APP_FIXIT_AUTO_MAX_RECLAIM_GB", Apply: ApplyLive,
		Title:       "Automatic cleanup size limit",
		Description: "Most gigabytes one fix may remove without a click. A larger cleanup is refused and reported. From 1 to 10000.",
	}, 1, 10000)
	registerLimit(Definition{
		Key: KeyDeployApprovalClaimTimeoutSec, Category: CategoryDeploys, Default: "900", Env: "APP_DEPLOY_APPROVAL_CLAIM_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Deploy approval claim timeout",
		Description: "Seconds an approving claim may stand before recovery treats its claimer as gone. From 30 to 86400. The next recovery pass uses a changed value.",
	}, 30, 86400)
	registerLimit(Definition{
		Key: KeyApproveDigestCheckTimeoutSec, Category: CategoryDeploys, Default: "0", Env: "APP_APPROVE_DIGEST_CHECK_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Approval digest check timeout",
		Description: "Seconds the registry digest check may take when an approval is granted. 0 uses the request deadline. From 0 to 600.",
	}, 0, 600)
	registerLimit(Definition{
		Key: KeyGitAccessCacheTTL, Category: CategoryDeploys, Default: "60", Env: "APP_GIT_ACCESS_CACHE_TTL_SECONDS", Apply: ApplyLive,
		Title:       "Git access check cache",
		Description: "Seconds the live provider check behind a git connection's access view is reused, so the dashboard cannot hammer the provider. From 5 to 3600.",
	}, 5, 3600)
	registerLimit(Definition{
		Key: KeyGitAccessNamesMax, Category: CategoryDeploys, Default: "25", Env: "APP_GIT_ACCESS_NAMES_MAX", Apply: ApplyLive,
		Title:       "Git access account names",
		Description: "Most account or group names a git connection's access view lists; the total count is still reported. From 1 to 200.",
	}, 1, 200)
}
