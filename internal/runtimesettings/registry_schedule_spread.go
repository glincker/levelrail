package runtimesettings

// Keys for finding and spreading schedules that start together.
const (
	KeyScheduleSpreadWindow  = "schedules.spread_window"
	KeyScheduleSpreadCrowded = "schedules.spread_crowded"
	KeyScheduleSpreadStep    = "schedules.spread_step_minutes"
	KeyScheduleSpreadFixed   = "schedules.spread_fixed"
	KeyScheduleSpreadMaxRows = "schedules.spread_max_rows"
	KeyBackupCatchUpMinGap   = "backup.catch_up_min_gap_hours"
)

func init() {
	// ref: 572451f2aa0b
	Register(Definition{
		Key: KeyBackupCatchUpMinGap, Category: CategoryRetention, Kind: KindInt, Default: "12", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 23),
		Title:       "Skip a restart catch-up this soon after a backup",
		Description: "After a restart, a missed daily backup is skipped when the last one succeeded less than this many hours before the missed time, as after its time was moved. 0 always catches up.",
	})
	Register(Definition{
		Key: KeyScheduleSpreadWindow, Category: CategoryDeploys, Kind: KindString, Default: "01:00-05:00", Apply: ApplyLive,
		CheckValue:  func(v string) error { _, _, _, err := ParseBackupWindow(v); return err },
		Title:       "Spread schedules inside",
		Description: "Server local time window such as 01:00-05:00 in which new times are picked for schedules that start together.",
	})
	Register(Definition{
		Key: KeyScheduleSpreadCrowded, Category: CategoryDeploys, Kind: KindInt, Default: "3", Apply: ApplyLive,
		CheckValue:  intRangeCheck(2, 100),
		Title:       "Crowded minute: schedules starting together",
		Description: "A minute in which at least this many schedules start on one server counts as crowded.",
	})
	Register(Definition{
		Key: KeyScheduleSpreadStep, Category: CategoryDeploys, Kind: KindInt, Default: "5", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 60),
		Title:       "Minutes between spread start times",
		Description: "New start times are picked this many minutes apart.",
	})
	Register(Definition{
		Key: KeyScheduleSpreadFixed, Category: CategoryDeploys, Kind: KindString, Default: "", Apply: ApplyLive,
		Title:       "Schedules that are never moved",
		Description: "Ids from the spread plan, separated by commas, such as task:web/st_1. These keep their time.",
	})
	Register(Definition{
		Key: KeyScheduleSpreadMaxRows, Category: CategoryDeploys, Kind: KindInt, Default: "200", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 1000),
		Title:       "Most schedules moved in one spread",
		Description: "A spread plan proposes new times for at most this many schedules.",
	})
}
