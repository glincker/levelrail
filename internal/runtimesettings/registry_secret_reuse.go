package runtimesettings

// KeySecretsReuseMinLength is the shortest secret value compared between apps.
const KeySecretsReuseMinLength = "secrets.reuse_min_length" //nolint:gosec // G101: a setting key, not a credential

func init() {
	// ref: 1f995af85b23
	registerLimit(Definition{
		Key: KeySecretsReuseMinLength, Category: CategorySecurity, Default: "12", Env: "APP_SECRETS_REUSE_MIN_LENGTH", Apply: ApplyLive,
		Title:       "Reused secrets: shortest value",
		Description: "Secret values shorter than this many characters are never compared between apps. From 8 to 128.",
	}, 8, 128)
}
