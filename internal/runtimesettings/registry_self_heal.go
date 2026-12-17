package runtimesettings

// Self-heal and probe history settings.
const (
	KeyHealthSelfHeal     = "health.self_heal"
	KeyHealthProbeHistory = "health.probe_history"
	KeyHealthProbePersist = "health.probe_persist_interval"
)

// MaxProbeHistory is the largest health.probe_history, which also bounds the boot load.
const MaxProbeHistory = 500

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
		Apply: ApplyLive, CheckValue: intRangeCheck(1, MaxProbeHistory),
		Title:       "Probe results kept per app",
		Description: "How many liveness and startup probe results are kept for each app, from 1 to 500.",
	})
	Register(Definition{
		Key: KeyHealthProbePersist, Category: CategoryDeploys, Kind: KindDuration, Default: "5m",
		Apply:       ApplyLive,
		Title:       "Probe history sample interval",
		Description: "Changed probe results are stored at once. An unchanged result is stored again after this long.",
	})
}
