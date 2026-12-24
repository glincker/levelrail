package runtimesettings

// KeyCPDRDrillTarget is the longest restore drill, in minutes, the doctor accepts as healthy.
const KeyCPDRDrillTarget = "cp_dr.drill_target_minutes"

// KeyCPDRRehearsalMaxAge is the age in days after which the last recovery rehearsal counts as out of date.
const KeyCPDRRehearsalMaxAge = "cp_dr.rehearsal_max_age_days"

func init() {
	Register(Definition{
		Key: KeyCPDRDrillTarget, Category: CategoryRetention, Kind: KindInt, Default: "0",
		Env: "APP_CONTROL_PLANE_DR_DRILL_TARGET_MINUTES", Apply: ApplyLive, CheckValue: intRangeCheck(0, 10080),
		Title:       "Control plane restore drill target (minutes)",
		Description: "The doctor warns when the last restore drill took longer than this, a stand-in for the recovery time you can accept. 0 turns the check off. A real restore also needs a machine and DNS, so the drill time is a lower bound.",
	})
	Register(Definition{
		Key: KeyCPDRRehearsalMaxAge, Category: CategoryRetention, Kind: KindInt, Default: "90",
		Env: "APP_CONTROL_PLANE_DR_REHEARSAL_MAX_AGE_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 3650),
		Title:       "Recovery rehearsal reminder (days)",
		Description: "The inbox reminds root users to run a new recovery rehearsal when the last one is older than this many days, from 1 to 3650. 0 turns the reminder off. A failed rehearsal or a missed target is always shown.",
	})
}
