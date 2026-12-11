package runtimesettings

import "time"

// KeyAppsStartAfterTimeout bounds how long an app waits for what it starts after.
const KeyAppsStartAfterTimeout = "apps.start_after_timeout"

const (
	minStartAfterTimeout = 5 * time.Second
	maxStartAfterTimeout = time.Hour
)

func init() {
	// ref: 5a23656de8a0
	Register(Definition{
		Key: KeyAppsStartAfterTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "5m",
		Env: "APP_START_AFTER_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(minStartAfterTimeout, maxStartAfterTimeout),
		Title:       "Start-after wait",
		Description: "How long an app that starts after another app or database waits for it before starting anyway, from 5s to 1h; a change applies on the next reconcile pass.",
	})
}
