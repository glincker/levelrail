package runtimesettings

// Terminal session recording settings.
const (
	KeyTerminalRecordingEnabled       = "terminal.recording.enabled"
	KeyTerminalRecordingRequired      = "terminal.recording.required"
	KeyTerminalRecordingRetentionDays = "terminal.recording.retention_days"
	KeyTerminalRecordingMaxSessionMB  = "terminal.recording.max_session_mb"
	KeyTerminalRecordingMaxAppMB      = "terminal.recording.max_app_mb"
	KeyTerminalRecordingMaxTotalMB    = "terminal.recording.max_total_mb"
	KeyTerminalRecordingQueueChunks   = "terminal.recording.queue_chunks"
)

func init() {
	Register(Definition{
		Key: KeyTerminalRecordingEnabled, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_TERMINAL_RECORDING_ENABLED", Apply: ApplyLive, FailClosed: true,
		Title:       "Record terminal sessions",
		Description: "Record the output of web and CLI terminal sessions, encrypted, and show a notice in the terminal. Input the shell echoes back is part of the output. Masking of secrets is best effort. One-off commands run without a terminal are not recorded.",
	})
	Register(Definition{
		Key: KeyTerminalRecordingRequired, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_TERMINAL_RECORDING_REQUIRED", Apply: ApplyLive, FailClosed: true,
		Title:       "Require terminal recording",
		Description: "Record every terminal session, even when recording is otherwise off. Refuse a session that cannot be recorded, and close one whose recording stops or reaches its size limit.",
	})
	Register(Definition{
		Key: KeyTerminalRecordingRetentionDays, Category: CategoryRetention, Kind: KindInt, Default: "30",
		Env: "APP_TERMINAL_RECORDING_RETENTION_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 3650),
		Title:       "Terminal recording retention (days)",
		Description: "Recordings older than this are deleted.",
	})
	Register(Definition{
		Key: KeyTerminalRecordingMaxSessionMB, Category: CategoryRetention, Kind: KindInt, Default: "10",
		Env: "APP_TERMINAL_RECORDING_MAX_SESSION_MB", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1024),
		Title:       "Terminal recording size per session (MB)",
		Description: "A recording stops at this much stored output and is marked truncated. The terminal keeps working unless recording is required.",
	})
	Register(Definition{
		Key: KeyTerminalRecordingMaxAppMB, Category: CategoryRetention, Kind: KindInt, Default: "500",
		Env: "APP_TERMINAL_RECORDING_MAX_APP_MB", Apply: ApplyLive, CheckValue: intRangeCheck(1, 102400),
		Title:       "Terminal recording size per app (MB)",
		Description: "When one app's recordings exceed this, its oldest ones are removed and each removal is audited. Other apps are not affected.",
	})
	Register(Definition{
		Key: KeyTerminalRecordingMaxTotalMB, Category: CategoryRetention, Kind: KindInt, Default: "5000",
		Env: "APP_TERMINAL_RECORDING_MAX_TOTAL_MB", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1048576),
		Title:       "Terminal recording size for all apps (MB)",
		Description: "When all recordings together exceed this, the app using the most loses its oldest ones first and each removal is audited.",
	})
	Register(Definition{
		Key: KeyTerminalRecordingQueueChunks, Category: CategoryRetention, Kind: KindInt, Default: "256",
		Env: "APP_TERMINAL_RECORDING_QUEUE_CHUNKS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 4096),
		Title:       "Terminal recording queue size",
		Description: "Output reads that may wait to be stored. A full queue ends the recording as truncated.",
	})
}
