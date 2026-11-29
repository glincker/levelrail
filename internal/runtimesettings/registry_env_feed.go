package runtimesettings

// KeyEnvChangeFeedHours is how far back the attention feed looks for env edits.
const KeyEnvChangeFeedHours = "env.change_feed.hours"

func init() {
	Register(Definition{
		Key: KeyEnvChangeFeedHours, Category: CategoryObservability, Kind: KindInt, Default: "24",
		Env: "APP_ENV_CHANGE_FEED_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 720),
		Title:       "Env change feed window",
		Description: "Hours back the notification centre lists env edits per app, from 0 to 720. 0 turns the feed off. Items name the keys and who changed them, never values, and protected environments raise a warning.",
	})
}
