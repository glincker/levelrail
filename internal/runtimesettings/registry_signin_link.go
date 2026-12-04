package runtimesettings

// Settings for the sign-in links a CLI mints for its own account.
const (
	KeyAuthSignInLinkTTLSeconds = "auth.sign_in_link_ttl_seconds"
	KeyAuthSignInLinkPerHour    = "auth.sign_in_link_per_hour"
)

func init() {
	// ref: 434e9e09f878
	registerLimit(Definition{
		Key: KeyAuthSignInLinkTTLSeconds, Category: CategorySecurity, Default: "120", Env: "APP_AUTH_SIGN_IN_LINK_TTL_SECONDS", Apply: ApplyLive,
		Title:       "Terminal sign-in link lifetime",
		Description: "Seconds a one-time sign-in link made from the command line stays usable, from 30 to 600. Applies to links made after the change.",
	}, 30, 600)
	registerLimit(Definition{
		Key: KeyAuthSignInLinkPerHour, Category: CategorySecurity, Default: "10", Env: "APP_AUTH_SIGN_IN_LINK_PER_HOUR", Apply: ApplyLive,
		Title:       "Terminal sign-in links per hour",
		Description: "How many one-time sign-in links one account may make from the command line in an hour, from 1 to 100.",
	}, 1, 100)
}
