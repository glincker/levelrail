package runtimesettings

// KeySecretExpiryWarnDays is how far ahead a secret expiry date is listed and alerted.
const KeySecretExpiryWarnDays = "secrets.expiry_warn_days" //nolint:gosec // setting key, not a credential

func init() {
	// ref: 7d20b6e1f9a3
	registerLimit(Definition{
		Key: KeySecretExpiryWarnDays, Category: CategorySecurity, Default: "14", Env: "APP_SECRET_EXPIRY_WARN_DAYS", Apply: ApplyLive,
		Title:       "Secret expiry: warning window",
		Description: "Days before an app secret's expiry date it shows in the expiring list and the first alert fires, from 1 to 365. Alerts repeat once at 7 days and once at 1 day when those are inside the window.",
	}, 1, 365)
}
