package runtimesettings

// Settings for the one-time dashboard login links an instance admin makes.
const (
	KeyAuthLoginLinkEnabled    = "auth.login_link_enabled"
	KeyAuthLoginLinkTTLSeconds = "auth.login_link_ttl_seconds"
)

func init() {
	// ref: dfa2fc0da742
	Register(Definition{
		Key: KeyAuthLoginLinkEnabled, Category: CategorySecurity, Kind: KindBool, Default: "true",
		Env: "APP_AUTH_LOGIN_LINK_ENABLED", Apply: ApplyLive,
		Title:       "One-time login links",
		Description: "Instance admins can make a single-use link that signs a person into the dashboard. Turning it off also stops outstanding links.",
	})
	registerLimit(Definition{
		Key: KeyAuthLoginLinkTTLSeconds, Category: CategorySecurity, Default: "300", Env: "APP_AUTH_LOGIN_LINK_TTL_SECONDS", Apply: ApplyLive,
		Title:       "One-time login link lifetime",
		Description: "Seconds a one-time login link stays usable, from 30 to 900. A request can only ask for a shorter time.",
	}, 30, 900)
}
