package runtimesettings

import "time"

// Shared variable rotation restarts the apps that inherit the value one at a time.
const (
	KeySecretRotationBatch = "secrets.rotation_batch_size"
	KeySecretRotationPause = "secrets.rotation_pause"
)

func init() {
	Register(Definition{
		Key: KeySecretRotationBatch, Category: CategorySecurity, Kind: KindInt, Default: "0",
		Env: "APP_SECRET_ROTATION_BATCH", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 200),
		Title:       "Apps restarted per shared rotation run",
		Description: "0 restarts every app that inherits a rotated shared variable in one run. Otherwise the run stops after this many apps and a repeat call or the next sweep continues with the rest.",
	})
	Register(Definition{
		Key: KeySecretRotationPause, Category: CategorySecurity, Kind: KindDuration, Default: "5s",
		Env: "APP_SECRET_ROTATION_PAUSE", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(time.Second, 30*time.Minute),
		Title:       "Pause between apps on shared rotation",
		Description: "How long a shared variable rotation waits after one app is restarted before it restarts the next, so a bad value is caught on the first app.",
	})
}
