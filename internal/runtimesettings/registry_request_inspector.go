package runtimesettings

import "time"

// Request inspector limits, see docs/request-inspector.md.
const (
	KeyRequestInspectorDefaultDuration   = "request_inspector.default_duration"
	KeyRequestInspectorMaxDuration       = "request_inspector.max_duration"
	KeyRequestInspectorMaxRequests       = "request_inspector.max_requests"
	KeyRequestInspectorMaxBodyBytes      = "request_inspector.max_body_bytes"
	KeyRequestInspectorMaxTotalBytes     = "request_inspector.max_total_bytes"
	KeyRequestInspectorReplayTimeout     = "request_inspector.replay_timeout"
	KeyRequestInspectorReplayMaxBytes    = "request_inspector.replay_max_bytes"
	KeyRequestInspectorRetention         = "request_inspector.retention"
	KeyRequestInspectorReplayCredentials = "request_inspector.replay_credentials"
)

func init() {
	// ref: 3369d4f71571
	for _, d := range []Definition{
		{Key: KeyRequestInspectorDefaultDuration, Kind: KindDuration, Default: "15m", Env: "APP_REQUEST_INSPECTOR_DEFAULT_DURATION",
			CheckValue: durationRangeCheck(time.Minute, 24*time.Hour), Title: "Request capture default duration",
			Description: "How long a request capture runs when the operator does not say. It stops by itself."},
		{Key: KeyRequestInspectorMaxDuration, Kind: KindDuration, Default: "1h", Env: "APP_REQUEST_INSPECTOR_MAX_DURATION",
			CheckValue: durationRangeCheck(time.Minute, 24*time.Hour), Title: "Request capture longest duration",
			Description: "The longest a request capture may be started for."},
		{Key: KeyRequestInspectorMaxRequests, Kind: KindInt, Default: "100", Env: "APP_REQUEST_INSPECTOR_MAX_REQUESTS",
			CheckValue: intRangeCheck(1, 1000), Title: "Captured requests kept per app",
			Description: "The newest requests kept per app in memory. Older ones are dropped."},
		{Key: KeyRequestInspectorMaxBodyBytes, Kind: KindInt, Default: "65536", Env: "APP_REQUEST_INSPECTOR_MAX_BODY_BYTES",
			CheckValue: intRangeCheck(0, 4<<20), Title: "Captured body size limit",
			Description: "Bytes of each request body kept. A longer body is marked truncated and cannot be replayed."},
		{Key: KeyRequestInspectorMaxTotalBytes, Kind: KindInt, Default: "33554432", Env: "APP_REQUEST_INSPECTOR_MAX_TOTAL_BYTES",
			CheckValue: intRangeCheck(1<<20, 512<<20), Title: "Request capture memory limit",
			Description: "Memory all request captures together may hold, in bytes. The oldest requests are dropped first."},
		{Key: KeyRequestInspectorReplayTimeout, Kind: KindDuration, Default: "30s", Env: "APP_REQUEST_INSPECTOR_REPLAY_TIMEOUT",
			CheckValue: durationRangeCheck(time.Second, 5*time.Minute), Title: "Request replay timeout",
			Description: "How long a replayed request may take before it is given up."},
		{Key: KeyRequestInspectorReplayMaxBytes, Kind: KindInt, Default: "65536", Env: "APP_REQUEST_INSPECTOR_REPLAY_MAX_BYTES",
			CheckValue: intRangeCheck(0, 4<<20), Title: "Replay response size limit",
			Description: "Bytes of a replay response returned to the operator."},
		{Key: KeyRequestInspectorRetention, Kind: KindDuration, Default: "15m", Env: "APP_REQUEST_INSPECTOR_RETENTION",
			CheckValue: durationRangeCheck(0, 24*time.Hour), Title: "Captured requests kept after a capture ends",
			Description: "How long captured requests stay readable after a capture ends, before they are dropped from memory."},
	} {
		d.Category, d.Apply = CategoryObservability, ApplyLive
		Register(d)
	}
	Register(Definition{
		Key: KeyRequestInspectorReplayCredentials, Category: CategoryObservability, Kind: KindBool, Default: "false",
		Env: "APP_REQUEST_INSPECTOR_REPLAY_CREDENTIALS", Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true,
		Title:       "Replay with the visitor's sign-in headers",
		Description: "When on, replaying a captured request resends its Authorization and Cookie headers, so the app acts as that visitor. Off by default. Proxy-Authorization is never resent.",
	})
}
