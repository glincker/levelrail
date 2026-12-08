package runtimesettings

import "time"

// Change stream caps, so one caller cannot pin unbounded connections or memory.
const (
	KeyChangesStreamMaxPerCaller = "events.changes_max_streams_per_caller"
	KeyChangesStreamBuffer       = "events.changes_buffer"
	KeyChangesStreamHeartbeat    = "events.changes_heartbeat"
	KeyMaxLiveStreams            = "events.max_live_streams"
	KeyChangesStreamSettle       = "events.changes_settle"
	KeyChangesStreamMinGap       = "events.changes_min_gap"
	KeyDashboardStreamFallback   = "dashboard.stream_fallback_seconds"
	KeyDashboardIdlePause        = "dashboard.idle_pause_seconds"
	KeyDashboardSlowLoadHint     = "dashboard.slow_load_hint_ms"
)

func init() {
	registerLimit(Definition{
		Key: KeyChangesStreamMaxPerCaller, Category: CategoryObservability, Default: "4", Env: "APP_CHANGES_STREAM_MAX_PER_CALLER", Apply: ApplyLive,
		Title:       "Change stream: streams per caller",
		Description: "Most live change streams one user or token may hold open at once. From 1 to 32. Extra connections get 429.",
	}, 1, 32)
	registerLimit(Definition{
		Key: KeyMaxLiveStreams, Category: CategoryObservability, Default: "500", Env: "APP_MAX_LIVE_STREAMS", Apply: ApplyLive,
		Title:       "Live streams: total cap",
		Description: "Most log, event and progress streams the control plane serves at once. From 10 to 20000. Extra connections get 503 with Retry-After.",
	}, 10, 20000)
	registerLimit(Definition{
		Key: KeyChangesStreamBuffer, Category: CategoryObservability, Default: "64", Env: "APP_CHANGES_STREAM_BUFFER", Apply: ApplyLive,
		Title:       "Change stream: buffer per stream",
		Description: "Queued change nudges per open stream before new ones are coalesced. From 8 to 1024. Applies to streams opened after the change.",
	}, 8, 1024)
	Register(Definition{
		Key: KeyChangesStreamHeartbeat, Category: CategoryObservability, Kind: KindDuration, Default: "20s", Env: "APP_CHANGES_STREAM_HEARTBEAT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(5*time.Second, 5*time.Minute),
		Title:      "Change stream: heartbeat", Description: "How often an idle change stream sends a keepalive and re-reads the caller's access, from 5s to 5m.",
	})
	Register(Definition{
		Key: KeyChangesStreamSettle, Category: CategoryObservability, Kind: KindDuration, Default: "250ms", Env: "APP_CHANGES_STREAM_SETTLE", Apply: ApplyLive,
		CheckValue: durationRangeCheck(50*time.Millisecond, 5*time.Second),
		Title:      "Change stream: settle delay", Description: "How long a write waits before it nudges open dashboards, so one burst of writes sends one nudge and the refetch sees committed rows. From 50ms to 5s.",
	})
	Register(Definition{
		Key: KeyChangesStreamMinGap, Category: CategoryObservability, Kind: KindDuration, Default: "1s", Env: "APP_CHANGES_STREAM_MIN_GAP", Apply: ApplyLive,
		CheckValue: durationRangeCheck(0, time.Minute),
		Title:      "Change stream: minimum gap per topic", Description: "Fewest time between two nudges of one topic, so a busy write period sends a steady trickle, not a refetch storm. From 0s to 1m; 0s turns the limit off.",
	})
	registerLimit(Definition{
		Key: KeyDashboardStreamFallback, Category: CategoryObservability, Default: "120", Env: "APP_DASHBOARD_STREAM_FALLBACK_SECONDS", Apply: ApplyLive,
		Title:       "Dashboard: slow poll while live",
		Description: "How often an open dashboard still re-reads a list the live change stream covers, as a safety net. From 30 to 3600 seconds. Lists poll at their normal pace when the stream is down.",
	}, 30, 3600)
	registerLimit(Definition{
		Key: KeyDashboardIdlePause, Category: CategoryObservability, Default: "600", Env: "APP_DASHBOARD_IDLE_PAUSE_SECONDS", Apply: ApplyLive,
		Title:       "Dashboard: pause polling when idle",
		Description: "Seconds without a click, key or pointer move before a dashboard tab stops polling. It catches up on the next input. 0 keeps polling (for a wall display). Up to 86400.",
	}, 0, 86400)
	registerLimit(Definition{
		Key: KeyDashboardSlowLoadHint, Category: CategoryObservability, Default: "6000", Env: "APP_DASHBOARD_SLOW_LOAD_HINT_MS", Apply: ApplyLive,
		Title:       "Dashboard: slow load hint delay",
		Description: "Milliseconds a page may stay loading before the dashboard shows a slow load hint with Retry and a link to system health. From 1000 to 60000.",
	}, 1000, 60000)
}
