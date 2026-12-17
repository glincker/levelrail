package runtimesettings

// KeyAlertsDeployOutcomeTimeoutSeconds bounds one deploy result notification.
const KeyAlertsDeployOutcomeTimeoutSeconds = "alerts.deploy_outcome_timeout_seconds"

func init() {
	// ref: 3966fff9b5c3
	Register(Definition{
		Key: KeyAlertsDeployOutcomeTimeoutSeconds, Category: CategoryObservability, Kind: KindInt, Default: "60",
		Apply: ApplyLive, CheckValue: intRangeCheck(5, 600),
		Title:       "Deploy result notification timeout",
		Description: "How many seconds sending one deploy result to its notification channels may take, from 5 to 600.",
	})
}
