package runtimesettings

import "time"

// Settings of the forced stop finding.
const (
	KeyCleanStopWindow          = "apps.clean_stop_window" //nolint:gosec // G101: a setting key, not a credential
	KeyCleanStopAttentionForced = "apps.clean_stop_attention_forced"
	KeyCleanStopWaitFactor      = "apps.clean_stop_wait_factor" //nolint:gosec // G101: a setting key, not a credential
	KeyCleanStopUnhealthyWindow = "apps.clean_stop_unhealthy_window"
)

func init() {
	// ref: 0779eb8e9c50
	Register(Definition{
		Key: KeyCleanStopWindow, Category: CategoryObservability, Kind: KindInt, Default: "8",
		Env: "APP_CLEAN_STOP_WINDOW", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Stops counted for clean stops",
		Description: "How many of an app's latest stops are counted when saying how often it was killed.",
	})
	Register(Definition{
		Key: KeyCleanStopAttentionForced, Category: CategoryObservability, Kind: KindInt, Default: "3",
		Env: "APP_CLEAN_STOP_ATTENTION_FORCED", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Forced stops before attention",
		Description: "How many forced stops among the counted ones raise an attention item.",
	})
	Register(Definition{
		Key: KeyCleanStopWaitFactor, Category: CategoryObservability, Kind: KindInt, Default: "3",
		Env: "APP_CLEAN_STOP_WAIT_FACTOR", Apply: ApplyLive, CheckValue: intRangeCheck(2, 10),
		Title:       "Stop wait factor",
		Description: "How much longer the fix lets a slow app take to stop. It never exceeds runtime.stop_timeout_max_seconds.",
	})
	Register(Definition{
		Key: KeyCleanStopUnhealthyWindow, Category: CategoryObservability, Kind: KindDuration, Default: "5m",
		Env: "APP_CLEAN_STOP_UNHEALTHY_WINDOW", Apply: ApplyLive, CheckValue: durationRangeCheck(0, time.Hour),
		Title:       "Ignore stops after a failed health check",
		Description: "A stop this soon after a failed health check is not counted, because a hung app is killed for another reason.",
	})
}
