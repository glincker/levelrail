package runtimesettings

// KeyAlertsChannelFailStreak is the run of failed deliveries after which a channel is reported as failing.
const KeyAlertsChannelFailStreak = "alerts.channel_fail_streak"

func init() {
	// ref: ced1972b04f3
	Register(Definition{
		Key: KeyAlertsChannelFailStreak, Category: CategoryObservability, Kind: KindInt, Default: "3",
		Env: "APP_ALERTS_CHANNEL_FAIL_STREAK", Apply: ApplyLive, CheckValue: intRangeCheck(1, 50),
		Title:       "Failing channel streak",
		Description: "Failed deliveries in a row after which a notification channel is reported as failing in the inbox and the notice is sent through another channel, from 1 to 50.",
	})
}
