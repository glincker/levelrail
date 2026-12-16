package runtimesettings

// Self-heal and probe history settings.
const (
	KeyHealthSelfHeal     = "health.self_heal"
	KeyHealthProbeHistory = "health.probe_history"
)

func init() {
	// ref: c9c0b8270262
	Register(Definition{
		Key: KeyHealthSelfHeal, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Apply:       ApplyLive,
		Title:       "Self-heal apps by default",
		Description: "Let the reconciler recreate or restart an app's containers on its own. An app's own health.selfHeal or self-heal switch wins. Read on every pass.",
	})
	Register(Definition{
		Key: KeyHealthProbeHistory, Category: CategoryDeploys, Kind: KindInt, Default: "50",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 500),
		Title:       "Probe results kept per app",
		Description: "How many liveness and startup probe results are kept in memory for each app, from 1 to 500. A control plane restart clears them.",
	})
}
