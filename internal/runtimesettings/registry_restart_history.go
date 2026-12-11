package runtimesettings

// KeyRestartHistoryKeep bounds the stored restarts of each app.
const KeyRestartHistoryKeep = "apps.restart_history_keep"

func init() {
	// ref: 8eb815d712c2
	Register(Definition{
		Key: KeyRestartHistoryKeep, Category: CategoryObservability, Kind: KindInt, Default: "50",
		Env: "APP_RESTART_HISTORY_KEEP", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "Restart history length",
		Description: "How many container restarts are kept for each app, from 1 to 1000. Older ones are removed as new ones arrive.",
	})
}
