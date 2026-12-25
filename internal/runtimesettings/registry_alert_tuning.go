package runtimesettings

// Alert tuning setting keys.
const (
	KeyAlertsTuningNoisyPerWeek   = "alerts.tuning_noisy_per_week"
	KeyAlertsTuningMutedFirings   = "alerts.tuning_muted_firings"
	KeyAlertsTuningNoDataMinutes  = "alerts.tuning_no_data_minutes"
	KeyAlertsTuningKeepMinutes    = "alerts.tuning_keep_minutes"
	KeyAlertsTuningLimitPercent   = "alerts.tuning_limit_percent"
	KeyAlertsTuningMaxSuggestions = "alerts.tuning_max_suggestions"
)

func init() {
	// ref: c9b3f72c04e0
	Register(Definition{
		Key: KeyAlertsTuningNoisyPerWeek, Category: CategoryObservability, Kind: KindInt, Default: "10",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "Noisy alert firings",
		Description: "Firings in one week from which the Tuning tab lists an alert rule as noisy, from 1 to 1000.",
	})
	Register(Definition{
		Key: KeyAlertsTuningMutedFirings, Category: CategoryObservability, Kind: KindInt, Default: "3",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "Always muted firings",
		Description: "Firings, all of them muted, from which the Tuning tab lists an alert rule as always muted, from 1 to 1000.",
	})
	Register(Definition{
		Key: KeyAlertsTuningNoDataMinutes, Category: CategoryObservability, Kind: KindInt, Default: "60",
		Apply: ApplyLive, CheckValue: intRangeCheck(5, 1440),
		Title:       "No data after",
		Description: "Minutes without a reading for a running app before the Tuning tab says its alert rule has no data, from 5 to 1440.",
	})
	Register(Definition{
		Key: KeyAlertsTuningKeepMinutes, Category: CategoryObservability, Kind: KindInt, Default: "30",
		Apply: ApplyLive, CheckValue: intRangeCheck(5, 1440),
		Title:       "Firings a suggestion must keep",
		Description: "A past firing this many minutes long counts as a real problem. A suggested limit must still fire for it, from 5 to 1440.",
	})
	Register(Definition{
		Key: KeyAlertsTuningLimitPercent, Category: CategoryObservability, Kind: KindInt, Default: "90",
		Apply: ApplyLive, CheckValue: intRangeCheck(50, 100),
		Title:       "Highest suggested limit",
		Description: "Highest alert limit the Tuning tab suggests, as a percent of the app's own CPU or memory limit, from 50 to 100.",
	})
	Register(Definition{
		Key: KeyAlertsTuningMaxSuggestions, Category: CategoryObservability, Kind: KindInt, Default: "20",
		Apply: ApplyLive, CheckValue: intRangeCheck(0, 200),
		Title:       "Suggestions per check",
		Description: "Most rules one tuning check replays on past data to suggest a limit, noisiest first. 0 lists findings without suggestions.",
	})
}
