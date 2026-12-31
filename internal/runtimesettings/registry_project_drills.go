package runtimesettings

// Project recovery drill limits.
const (
	KeyProjectDrillItemTimeoutSec = "projects.drill_item_timeout_seconds"
	KeyProjectDrillPollSec        = "projects.drill_poll_seconds"
	KeyProjectDrillTickSec        = "projects.drill_schedule_tick_seconds"
	KeyProjectDrillKeep           = "projects.drill_keep"
	KeyProjectDrillMinEveryHours  = "projects.drill_min_every_hours"
	KeyProjectDrillOverdueHours   = "projects.drill_overdue_grace_hours"
)

func init() {
	// ref: 95eeef97f900
	num := func(key, def, env, title, desc string, lo, hi int) {
		Register(Definition{Key: key, Category: CategoryDeploys, Kind: KindInt, Default: def, Env: env, Apply: ApplyLive, CheckValue: intRangeCheck(lo, hi), Title: title, Description: desc})
	}
	num(KeyProjectDrillItemTimeoutSec, "7200", "APP_PROJECT_DRILL_ITEM_TIMEOUT_SECONDS", "Recovery drill item timeout", "Longest one item of a project recovery drill may run.", 60, 172800)
	num(KeyProjectDrillPollSec, "5", "APP_PROJECT_DRILL_POLL_SECONDS", "Recovery drill poll", "How often a recovery drill reads the state of a running backup drill.", 1, 300)
	num(KeyProjectDrillTickSec, "300", "APP_PROJECT_DRILL_SCHEDULE_TICK_SECONDS", "Recovery drill schedule check", "How often scheduled recovery drills are checked.", 5, 3600)
	num(KeyProjectDrillKeep, "50", "APP_PROJECT_DRILL_KEEP", "Recovery drills kept", "How many recovery drills each project keeps.", 1, 1000)
	num(KeyProjectDrillMinEveryHours, "24", "APP_PROJECT_DRILL_MIN_EVERY_HOURS", "Shortest recovery drill cadence", "Shortest interval a project recovery drill schedule may use.", 1, 8760)
	num(KeyProjectDrillOverdueHours, "48", "APP_PROJECT_DRILL_OVERDUE_GRACE_HOURS", "Recovery drill overdue after", "Hours past the due time before a scheduled recovery drill shows as overdue.", 1, 8760)
}
