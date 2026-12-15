package runtimesettings

// KeySecretShareMaxTTLHours caps how long a one-time secret share link may live.
const KeySecretShareMaxTTLHours = "secrets.share_max_ttl_hours" //nolint:gosec // setting key, not a credential

func init() {
	// ref: caf36054a3cc
	registerLimit(Definition{
		Key: KeySecretShareMaxTTLHours, Category: CategorySecurity, Default: "168", Env: "APP_SECRET_SHARE_MAX_TTL_HOURS", Apply: ApplyLive,
		Title:       "Secret share: longest lifetime",
		Description: "Most hours a one-time secret share link may stay valid before it is deleted unread, from 1 to 720. A share asks for 24 hours unless told otherwise.",
	}, 1, 720)
}
