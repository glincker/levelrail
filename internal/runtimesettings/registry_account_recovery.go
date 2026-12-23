package runtimesettings

// Settings for the account recovery checks that keep an admin from being locked out.
const (
	KeyAuthRecoveryEmailVerifiedDays = "auth.recovery_email_verified_days"
	KeyAuthRecoveryNudge             = "auth.recovery_nudge"
	KeyAuthRecoveryNudgeDays         = "auth.recovery_nudge_days"
	KeyAuthRecoveryCodesWarnBelow    = "auth.recovery_codes_warn_below"
)

func init() {
	// ref: 87f28e6b9329
	registerLimit(Definition{
		Key: KeyAuthRecoveryEmailVerifiedDays, Category: CategorySecurity, Default: "30", Env: "APP_AUTH_RECOVERY_EMAIL_VERIFIED_DAYS", Apply: ApplyLive,
		Title:       "Recovery email test freshness",
		Description: "Days a successful test email counts as proof that recovery email works, from 1 to 365. After that the dashboard asks for a new test.",
	}, 1, 365)
	Register(Definition{
		Key: KeyAuthRecoveryNudge, Category: CategorySecurity, Kind: KindBool, Default: "true",
		Env: "APP_AUTH_RECOVERY_NUDGE", Apply: ApplyLive,
		Title:       "Account recovery reminders",
		Description: "Show the at risk banner and post one inbox reminder to an admin whose account recovery paths are missing or untested.",
	})
	registerLimit(Definition{
		Key: KeyAuthRecoveryNudgeDays, Category: CategorySecurity, Default: "7", Env: "APP_AUTH_RECOVERY_NUDGE_DAYS", Apply: ApplyLive,
		Title:       "Account recovery reminder spacing",
		Description: "Days between two inbox reminders about account recovery for the same admin, from 1 to 90.",
	}, 1, 90)
	registerLimit(Definition{
		Key: KeyAuthRecoveryCodesWarnBelow, Category: CategorySecurity, Default: "3", Env: "APP_AUTH_RECOVERY_CODES_WARN_BELOW", Apply: ApplyLive,
		Title:       "Recovery codes warning level",
		Description: "Warn an account with two-factor authentication when fewer than this many recovery codes remain, from 1 to 10.",
	}, 1, 10)
}
