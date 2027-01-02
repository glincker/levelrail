package runtimesettings

// Retention of the history no rule covered before, and how many rows one delete removes.
const (
	KeyFailedCallDays        = "retention.failed_call_days"
	KeyBuildQueueHistoryDays = "retention.build_queue_history_days"
	KeyRunHistoryDays        = "retention.run_history_days"
	KeyUsedLinkDays          = "retention.used_link_days"
	KeyHistoryDeleteBatch    = "retention.history_delete_batch"
	KeyTeamActivityDays      = "retention.team_activity_days"
)

func init() {
	// ref: 54d486de19b8
	for _, d := range []struct{ key, def, title, desc string }{
		{KeyFailedCallDays, "180", "Keep failed function calls for",
			"Days a failed function call and its input are kept for replay. The newest one of each function always stays. 0 keeps them forever."},
		{KeyBuildQueueHistoryDays, "180", "Keep build queue changes for",
			"Days a build queue pause, drain or resume entry is kept. 0 keeps them forever."},
		{KeyRunHistoryDays, "180", "Keep automation run history for",
			"Days finished log archive, sync, domain automation, fix and server recovery runs and closed forge deployments are kept. 0 keeps them forever."},
		{KeyUsedLinkDays, "90", "Keep used sign-in links for",
			"Days a used, revoked or expired one-time sign-in link is kept. 0 keeps them forever."},
	} {
		Register(Definition{
			Key: d.key, Category: CategoryRetention, Kind: KindInt, Default: d.def, Apply: ApplyLive,
			AllowedInts: RetentionPresets, Title: d.title, Description: d.desc,
		})
	}
	Register(Definition{
		Key: KeyTeamActivityDays, Category: CategoryRetention, Kind: KindInt, Default: "365", Apply: ApplyLive,
		Env: "APP_RETENTION_TEAM_ACTIVITY_DAYS", EnvLoose: true, AllowedInts: RetentionPresets,
		Title:       "Keep team activity and ended silences for",
		Description: "Days a team activity entry, or an alert silence after it ended, is kept. 0 keeps them forever.",
	})
	Register(Definition{
		Key: KeyHistoryDeleteBatch, Category: CategoryRetention, Kind: KindInt, Default: "500", Apply: ApplyLive,
		CheckValue:  intRangeCheck(10, 5000),
		Title:       "Rows one history delete removes",
		Description: "Most rows one delete statement of the history cleanup rules removes, from 10 to 5000. A smaller value blocks other writes for less time.",
	})
}
