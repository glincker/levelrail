package runtimesettings

import "time"

// Keys for detecting secrets that apps print into their own logs.
const (
	KeySecretLeakAlerts     = "security.log_leak_alerts"
	KeySecretLeakShapes     = "security.log_leak_shapes"
	KeySecretLeakWindow     = "security.log_leak_window"
	KeySecretLeakScanBytes  = "security.log_leak_scan_bytes"
	KeySecretLeakMaxPending = "security.log_leak_max_pending"
	KeySecretLeakPerApp     = "security.log_leak_max_per_app"
	KeySecretLeakFlushEvery = "security.log_leak_flush_interval"
)

func init() {
	// ref: 08207836a0a7
	Register(Definition{
		Key: KeySecretLeakAlerts, Category: CategorySecurity, Kind: KindBool, Default: "true",
		Env: "APP_LOG_LEAK_ALERTS", Apply: ApplyLive,
		Title:       "Alert when a secret shows up in app logs",
		Description: "Count masked secrets in app log lines and raise an inbox alert naming the app and secret, never the value. Off stops all detection on the log path. Running log streams pick up a change within seconds.",
	})
	Register(Definition{
		Key: KeySecretLeakShapes, Category: CategorySecurity, Kind: KindBool, Default: "true",
		Env: "APP_LOG_LEAK_SHAPES", Apply: ApplyLive,
		Title:       "Detect well known key shapes in app logs",
		Description: "Also report text shaped like a cloud, git host, payment or private key that is not a stored secret. Detection only: masking is unchanged.",
	})
	Register(Definition{
		Key: KeySecretLeakWindow, Category: CategorySecurity, Kind: KindDuration, Default: "24h",
		Env: "APP_LOG_LEAK_WINDOW", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 90*24*time.Hour),
		Title:       "Secret in logs alert window",
		Description: "At most one alert per app and secret in this window. A dismissed finding stays quiet this long.",
	})
	registerLimit(Definition{Key: KeySecretLeakScanBytes, Category: CategorySecurity, Default: "16384",
		Env: "APP_LOG_LEAK_SCAN_BYTES", Apply: ApplyLive, Title: "Key shape scan length",
		Description: "Bytes of each app log line searched for key shapes, from 0 to 1048576."}, 0, 1048576)
	registerLimit(Definition{Key: KeySecretLeakMaxPending, Category: CategorySecurity, Default: "1000",
		Env: "APP_LOG_LEAK_MAX_PENDING", Apply: ApplyLive, Title: "Secret findings held between writes",
		Description: "Distinct app and secret findings counted in memory before the next write, from 1 to 100000. Further ones are counted on a later line."}, 1, 100000)
	registerLimit(Definition{Key: KeySecretLeakPerApp, Category: CategorySecurity, Default: "100",
		Env: "APP_LOG_LEAK_MAX_PER_APP", Apply: ApplyLive, Title: "Secret findings held per app",
		Description: "Most distinct findings one app may hold between writes, from 1 to 100000, so one app cannot use up the shared limit."}, 1, 100000)
	Register(Definition{
		Key: KeySecretLeakFlushEvery, Category: CategorySecurity, Kind: KindDuration, Default: "15s",
		Env: "APP_LOG_LEAK_FLUSH_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(5*time.Second, 10*time.Minute),
		Title:       "Secret finding write interval",
		Description: "How often counted secret findings are written, from 5 seconds to 10 minutes. Log streams only count; one worker writes.",
	})
}
