package runtimesettings

// Keys of the public status page email subscriptions.
const (
	KeyStatusEmailSubscriptions = "status_page.email_subscriptions"
	KeyStatusSubscriberConfirm  = "status_page.subscriber_confirm_hours"
	KeyStatusSubscribePerHour   = "status_page.subscribe_per_hour"
	KeyStatusSubscribeCooldown  = "status_page.subscribe_cooldown_minutes"
)

func init() {
	// ref: 7d7acc03c0fe
	Register(Definition{
		Key: KeyStatusEmailSubscriptions, Category: CategoryObservability, Kind: KindBool, Default: "false", Env: "APP_STATUS_EMAIL_SUBSCRIPTIONS", Apply: ApplyLive,
		Title:       "Status page email subscriptions",
		Description: "Lets visitors subscribe to the public status page by email for incident open and resolve mail. Off by default; the form also needs a configured mail provider.",
	})
	registerLimit(Definition{
		Key: KeyStatusSubscriberConfirm, Category: CategoryObservability, Default: "48", Env: "APP_STATUS_SUBSCRIBER_CONFIRM_HOURS", Apply: ApplyLive,
		Title:       "Status page subscriber confirmation window",
		Description: "Hours a status page subscription confirmation link stays valid. From 1 to 720.",
	}, 1, 720)
	registerLimit(Definition{
		Key: KeyStatusSubscribePerHour, Category: CategoryObservability, Default: "5", Env: "APP_STATUS_SUBSCRIBE_PER_HOUR", Apply: ApplyLive,
		Title:       "Status page subscribe attempts per hour",
		Description: "Most subscribe form submissions one client address may make per hour. From 1 to 1000.",
	}, 1, 1000)
	registerLimit(Definition{
		Key: KeyStatusSubscribeCooldown, Category: CategoryObservability, Default: "10", Env: "APP_STATUS_SUBSCRIBE_COOLDOWN_MINUTES", Apply: ApplyLive,
		Title:       "Status page subscribe cooldown",
		Description: "Minutes before the same pending address gets another confirmation mail. From 1 to 1440.",
	}, 1, 1440)
}
