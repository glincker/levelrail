package runtimesettings

// KeySecretRequestMaxTTLHours caps how long a secret request link may live.
const KeySecretRequestMaxTTLHours = "secrets.request_max_ttl_hours" //nolint:gosec // setting key, not a credential

func init() {
	// ref: 6540a4a69978
	registerLimit(Definition{
		Key: KeySecretRequestMaxTTLHours, Category: CategorySecurity, Default: "168", Env: "APP_SECRET_REQUEST_MAX_TTL_HOURS", Apply: ApplyLive,
		Title:       "Secret request: longest lifetime",
		Description: "Most hours a link that asks someone for a secret may stay open, from 1 to 720. A request asks for 24 hours unless told otherwise.",
	}, 1, 720)
}
