package runtimesettings

import "time"

// KeyTeamsInviteTTL is how long a new team invite stays valid.
const KeyTeamsInviteTTL = "teams.invite_ttl"

// Daily caps on mailed team invites. Over a cap the invite is still created, only the mail is skipped.
const (
	KeyTeamsInviteMailPerRecipient = "teams.invite_mail_per_recipient_day"
	KeyTeamsInviteMailPerTeam      = "teams.invite_mail_per_team_day"
)

func init() {
	// ref: 8f6c6f1f7086
	Register(Definition{
		Key: KeyTeamsInviteTTL, Category: CategorySecurity, Kind: KindDuration, Default: "168h",
		Env: "APP_TEAM_INVITE_TTL", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(time.Hour, 30*24*time.Hour),
		Title:       "Team invite lifetime",
		Description: "How long a new team invite link stays valid. An invite can ask for a shorter lifetime, never a longer one. Between 1h and 720h.",
	})
	registerLimit(Definition{
		Key: KeyTeamsInviteMailPerRecipient, Category: CategorySecurity, Default: "3", Env: "APP_TEAM_INVITE_MAIL_PER_RECIPIENT_DAY", Apply: ApplyLive,
		Title:       "Team invite emails per recipient",
		Description: "How many team invite emails one address may get in a day, counted over all teams, from 1 to 50. Over the limit the invite is still created and its link can be copied.",
	}, 1, 50)
	registerLimit(Definition{
		Key: KeyTeamsInviteMailPerTeam, Category: CategorySecurity, Default: "50", Env: "APP_TEAM_INVITE_MAIL_PER_TEAM_DAY", Apply: ApplyLive,
		Title:       "Team invite emails per team",
		Description: "How many invite emails one team may send in a day, from 1 to 1000. Over the limit the invite is still created and its link can be copied.",
	}, 1, 1000)
}
