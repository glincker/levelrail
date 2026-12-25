package runtimesettings

// KeyOnCallCheckDays is how far ahead the on-call reach check looks.
const KeyOnCallCheckDays = "oncall.check_days"

func init() {
	// ref: e99d789efb2b
	Register(Definition{
		Key: KeyOnCallCheckDays, Category: CategoryObservability, Kind: KindInt, Default: "28",
		Env: "APP_ONCALL_CHECK_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 90),
		Title:       "On-call reach check window (days)",
		Description: "Days ahead the on-call check looks for times when a page would reach nobody.",
	})
}
