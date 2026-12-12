package runtimesettings

// Bounds for the denied connection log of app egress sidecars.
const (
	KeyEgressDenialRetentionHours = "egress.denial_retention_hours"
	KeyEgressDenialMaxRows        = "egress.denial_max_rows"
	KeyEgressDenialAlertWindow    = "egress.denial_alert_window_minutes"
	KeyEgressDenialCollectSeconds = "egress.denial_collect_seconds"
)

func init() {
	// ref: 1c134e5e4f82
	Register(Definition{
		Key: KeyEgressDenialRetentionHours, Category: CategorySecurity, Kind: KindInt, Default: "72",
		Env: "LEVELRAIL_EGRESS_DENIAL_RETENTION_HOURS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 8760),
		Title:       "Denied connection retention",
		Description: "Hours the log of connections an app egress allowlist dropped is kept. 0 stops collecting.",
	})
	Register(Definition{
		Key: KeyEgressDenialMaxRows, Category: CategorySecurity, Kind: KindInt, Default: "10000",
		Env: "LEVELRAIL_EGRESS_DENIAL_MAX_ROWS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(100, 1000000),
		Title:       "Denied connection row cap",
		Description: "Most destinations kept across all apps in the denied connection log. The oldest go first.",
	})
	Register(Definition{
		Key: KeyEgressDenialAlertWindow, Category: CategorySecurity, Kind: KindInt, Default: "60",
		Env: "LEVELRAIL_EGRESS_DENIAL_ALERT_WINDOW_MINUTES", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 10080),
		Title:       "Denied host alert window",
		Description: "A newly denied host raises one alert per app and host within this many minutes.",
	})
	Register(Definition{
		Key: KeyEgressDenialCollectSeconds, Category: CategorySecurity, Kind: KindInt, Default: "60",
		Env: "LEVELRAIL_EGRESS_DENIAL_COLLECT_SECONDS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(5, 3600),
		Title:       "Denied connection collection interval",
		Description: "Seconds between reads of each app egress sidecar's drop counters.",
	})
}
