package runtimesettings

import "time"

// KeyShellSectionTimeout bounds each section of the shell bootstrap aggregate.
const KeyShellSectionTimeout = "shell.section_timeout"

// ShellSectionTimeoutMax keeps the aggregate inside the dashboard's 1500ms
// first paint wait, so a slow section is dropped instead of the whole body.
const ShellSectionTimeoutMax = 1200 * time.Millisecond

func init() {
	Register(Definition{
		Key: KeyShellSectionTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "1s",
		Env: "APP_SHELL_SECTION_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(200*time.Millisecond, ShellSectionTimeoutMax),
		Title:       "Shell bootstrap section timeout",
		Description: "How long one section of GET /api/v1/shell may take, from 200ms to 1.2s, kept under the dashboard's 1.5s first paint wait. A slower section is left out and the dashboard fetches it on its own. The next request uses a changed value.",
	})
}

// ShellLiveClientWait is how long the dashboard waits for GET /api/v1/shell/live
// (web/src/lib/shellLive.ts DEFAULT_TIMEOUT_MS; a test keeps the two equal).
const ShellLiveClientWait = 4 * time.Second

// ShellLiveSectionTimeoutMax leaves headroom under the client wait, so the
// slowest allowed entry still arrives before the client gives up.
const ShellLiveSectionTimeoutMax = ShellLiveClientWait - 500*time.Millisecond

// KeyShellLiveSectionTimeout bounds each entry of the background shell bundle.
const KeyShellLiveSectionTimeout = "shell.live_section_timeout"

// KeyShellLiveSlowSkip is how long an entry that timed out is left out of the bundle.
const KeyShellLiveSlowSkip = "shell.live_slow_skip"

// KeyShellLiveMaxEntryBytes caps one entry of the background shell bundle.
const KeyShellLiveMaxEntryBytes = "shell.live_max_entry_bytes"

// KeyShellLiveBundleReplays caps replays running at once inside one bundle call.
const KeyShellLiveBundleReplays = "shell.live_bundle_concurrency"

// KeyShellLiveTotalReplays caps replays running at once across all bundle calls.
const KeyShellLiveTotalReplays = "shell.live_total_concurrency"

func init() {
	Register(Definition{
		Key: KeyShellLiveSectionTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "2s",
		Env: "APP_SHELL_LIVE_SECTION_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(200*time.Millisecond, ShellLiveSectionTimeoutMax),
		Title:       "Shell background bundle entry timeout",
		Description: "How long one entry of GET /api/v1/shell/live may take, from 200ms to 3.5s, kept under the dashboard's 4s wait. A slower entry is left out and the dashboard fetches it on its own. The next request uses a changed value.",
	})
	Register(Definition{
		Key: KeyShellLiveSlowSkip, Category: CategoryNetworking, Kind: KindDuration, Default: "30s",
		Env: "APP_SHELL_LIVE_SLOW_SKIP", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 10*time.Minute),
		Title:       "Shell background bundle slow entry skip",
		Description: "How long an entry of GET /api/v1/shell/live that timed out is left out of the bundle, from 0 (never skip) to 10m, so a slow read is not started twice per page load.",
	})
	Register(Definition{
		Key: KeyShellLiveMaxEntryBytes, Category: CategoryNetworking, Kind: KindInt, Default: "262144",
		Env: "APP_SHELL_LIVE_MAX_ENTRY_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(1024, 4<<20),
		Title:       "Shell background bundle entry size",
		Description: "Largest body in bytes one entry of GET /api/v1/shell/live may carry, from 1024 to 4194304. A larger entry is left out and the dashboard fetches it on its own.",
	})
	Register(Definition{
		Key: KeyShellLiveBundleReplays, Category: CategoryNetworking, Kind: KindInt, Default: "8",
		Env: "APP_SHELL_LIVE_BUNDLE_CONCURRENCY", Apply: ApplyLive, CheckValue: intRangeCheck(1, 64),
		Title:       "Shell background bundle concurrency",
		Description: "How many entries of one bundle call (shell, home or app overview) are read at the same time, from 1 to 64. The rest wait their turn.",
	})
	Register(Definition{
		Key: KeyShellLiveTotalReplays, Category: CategoryNetworking, Kind: KindInt, Default: "32",
		Env: "APP_SHELL_LIVE_TOTAL_CONCURRENCY", Apply: ApplyLive, CheckValue: intRangeCheck(1, 512),
		Title:       "Shell background bundle total concurrency",
		Description: "How many bundle entries are read at the same time across all callers, from 1 to 512. Entries still waiting when the dashboard's wait ends are left out and fetched on their own.",
	})
}

// KeyDeployHistoryPageSize is how many attempts the history list returns when the request names no limit.
const KeyDeployHistoryPageSize = "deploy.history_page_size"

func init() {
	Register(Definition{
		Key: KeyDeployHistoryPageSize, Category: CategoryDeploys, Kind: KindInt, Default: "25",
		Env: "APP_DEPLOY_HISTORY_PAGE_SIZE", Apply: ApplyLive, CheckValue: intRangeCheck(1, 200),
		Title:       "Deploy history page size",
		Description: "How many deploy attempts GET /api/v1/apps/{name}/deploy-attempts returns when the request sets no limit, from 1 to 200. Older attempts load with the next cursor.",
	})
}

// KeyShellWarmInterval is how often the background warmer refreshes the costly shared summaries.
const KeyShellWarmInterval = "shell.warm_interval"

// KeyShellWarmEnabled turns the background summary warmer on or off.
const KeyShellWarmEnabled = "shell.warm_enabled"

func init() {
	Register(Definition{
		Key: KeyShellWarmInterval, Category: CategoryNetworking, Kind: KindDuration, Default: "20s",
		Env: "APP_SHELL_WARM_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(5*time.Second, 10*time.Minute),
		Title:       "Summary warm interval",
		Description: "How often a background task refreshes the security posture that dashboard summaries share, from 5s to 10m, so the first page after idle or a restart is not slow. Keep it under the posture cache time of 30s to stay warm.",
	})
	Register(Definition{
		Key: KeyShellWarmEnabled, Category: CategoryNetworking, Kind: KindBool, Default: "true",
		Env: "APP_SHELL_WARM_ENABLED", Apply: ApplyLive,
		Title:       "Summary warmer",
		Description: "Keeps the shared security posture fresh in the background so the first dashboard page after idle or a restart is not slow. Turn off to compute it only when asked.",
	})
}
