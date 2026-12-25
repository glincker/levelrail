package runtimesettings

// KeyUnusedIdleDays is how long an app may stay stopped, and a database without use, before the unused report lists it.
const KeyUnusedIdleDays = "unused.idle_days"

const unusedIdleDaysCeiling = 3650

func init() {
	// ref: 47e97fe877c2
	// No env seed: runtime setting only, read live by the report.
	Register(Definition{
		Key: KeyUnusedIdleDays, Category: CategoryRetention, Kind: KindInt, Default: "30",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, unusedIdleDaysCeiling),
		Title:       "Unused report: idle age",
		Description: "Days an app must have been stopped or asleep, with no deploy, before the unused report lists it, and days a running database must have had no use, from 1 to 3650. The report only lists; nothing is deleted.",
	})
}
