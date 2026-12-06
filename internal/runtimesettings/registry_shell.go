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
