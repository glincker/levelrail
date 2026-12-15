package runtimesettings

// KeyOnCallCheckInterval is how often unacknowledged firing alerts are checked against on-call escalation policies.
const KeyOnCallCheckInterval = "oncall.check_interval"

func init() {
	// ref: b4af7ed197ad
	Register(Definition{
		Key: KeyOnCallCheckInterval, Category: CategoryObservability, Kind: KindInt, Default: "60",
		Env: "APP_ONCALL_CHECK_INTERVAL", Apply: ApplyLive, CheckValue: intRangeCheck(10, 3600),
		Title:       "On-call escalation check interval (seconds)",
		Description: "Seconds between checks that send the next on-call escalation step for firing alerts nobody has acknowledged.",
	})
}
