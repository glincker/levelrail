package runtimesettings

// KeyIaCDriftIntervalSecs sets how often exported apps are compared with their repository copy.
const KeyIaCDriftIntervalSecs = "iac.drift_check_interval_seconds"

func init() {
	// ref: 6fd64b83913f
	Register(Definition{
		Key: KeyIaCDriftIntervalSecs, Category: CategoryDeploys, Kind: KindInt, Default: "0",
		Env: "APP_IAC_DRIFT_CHECK_INTERVAL_SECONDS", Apply: ApplyLive, CheckValue: func(v string) error {
			if v == "0" {
				return nil
			}
			return intRangeCheck(60, 86400)(v)
		},
		Title:       "Exported app drift check interval",
		Description: "Seconds between read only checks that compare each app exported to git with live state, from 60 to 86400, or 0 to turn the check off. A difference raises an iac.drift_detected event and a failing commit status on the base branch head (GitHub only), and iac.drift_cleared when they match again. Nothing is applied.",
	})
}
