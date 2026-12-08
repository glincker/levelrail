package runtimesettings

import "time"

// KeyTeamsInviteTTL is how long a new team invite stays valid.
const KeyTeamsInviteTTL = "teams.invite_ttl"

func init() {
	// ref: 8f6c6f1f7086
	Register(Definition{
		Key: KeyTeamsInviteTTL, Category: CategorySecurity, Kind: KindDuration, Default: "168h",
		Env: "APP_TEAM_INVITE_TTL", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(time.Hour, 30*24*time.Hour),
		Title:       "Team invite lifetime",
		Description: "How long a new team invite link stays valid. An invite can ask for a shorter lifetime, never a longer one. Between 1h and 720h.",
	})
}
