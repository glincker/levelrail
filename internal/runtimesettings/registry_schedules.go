package runtimesettings

// Bounds for the combined schedule timeline.
const (
	KeyScheduleOverviewDays    = "schedules.overview_days"
	KeyScheduleOverviewPerItem = "schedules.overview_per_item"
)

func init() {
	// ref: 68fdae9968f1
	Register(Definition{
		Key: KeyScheduleOverviewDays, Category: CategoryDeploys, Kind: KindInt, Default: "7",
		Env: "SCHEDULE_OVERVIEW_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 31),
		Title:       "Days shown on the schedule timeline",
		Description: "How far ahead the schedule timeline looks when a request names no range.",
	})
	Register(Definition{
		Key: KeyScheduleOverviewPerItem, Category: CategoryDeploys, Kind: KindInt, Default: "25",
		Env: "SCHEDULE_OVERVIEW_PER_ITEM", Apply: ApplyLive, CheckValue: intRangeCheck(1, 500),
		Title:       "Runs listed per schedule on the timeline",
		Description: "Caps how many upcoming runs one schedule adds, so a frequent job does not hide the others.",
	})
}
