package runtimesettings

// KeyAlertsGroupWindow batches firing alerts of one target into one message.
const KeyAlertsGroupWindow = "alerts.group_window_seconds"

// KeyAlertsTestFirePerMinute caps "Send test" on one alert rule.
const KeyAlertsTestFirePerMinute = "alerts.test_fire_per_minute"

func init() {
	// ref: ab16c38f6e98
	Register(Definition{
		Key: KeyAlertsGroupWindow, Category: CategoryObservability, Kind: KindInt, Default: "0",
		Env: "APP_ALERT_GROUP_WINDOW", Apply: ApplyLive, EnvConvert: stackSecondsFromEnv, CheckValue: intRangeCheck(0, 3600),
		Title:       "Group alerts for N seconds",
		Description: "How long firing alerts for one target wait to be sent as one combined message. 0 sends each alert at once. Grouped alerts show as grouped in the alert history.",
	})
	Register(Definition{
		Key: KeyAlertsTestFirePerMinute, Category: CategoryObservability, Kind: KindInt, Default: "3",
		Env: "APP_ALERTS_TEST_FIRE_PER_MINUTE", Apply: ApplyLive, CheckValue: intRangeCheck(1, 60),
		Title:       "Test sends per alert rule per minute",
		Description: "Most times one alert rule can send a test notification in a minute, so a stuck button cannot flood a channel.",
	})
}
