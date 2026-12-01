package runtimesettings

import "time"

// KeyRoleGrantMaxDuration caps how long one time-boxed role grant may last.
const KeyRoleGrantMaxDuration = "security.role_grant_max_duration"

func init() {
	Register(Definition{
		Key: KeyRoleGrantMaxDuration, Category: CategorySecurity, Kind: KindDuration, Default: "720h",
		Env: "APP_ROLE_GRANT_MAX_DURATION", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(time.Minute, 8760*time.Hour),
		Title:       "Longest time-boxed role grant",
		Description: "The longest a role granted with an expiry may last, from 1m to 8760h. Longer requests are refused. The role returns to the user's previous one when the time is up.",
	})
}
