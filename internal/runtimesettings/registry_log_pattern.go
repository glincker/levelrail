package runtimesettings

import "time"

// KeyLogPatternWatch is how long after a deploy new error patterns are raised.
const KeyLogPatternWatch = "logpattern.watch_window"

func init() {
	// ref: 5638690cf085
	Register(Definition{
		Key: KeyLogPatternWatch, Category: CategoryObservability, Kind: KindDuration, Default: "24h",
		Env: "APP_LOGPATTERN_WATCH_WINDOW", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 7*24*time.Hour),
		Title:       "New error pattern watch",
		Description: "For this long after a deploy, error lines that did not appear before it are raised in the attention feed. 0 turns it off.",
	})
}
