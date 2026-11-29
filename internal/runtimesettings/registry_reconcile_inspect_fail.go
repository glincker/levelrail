package runtimesettings

// KeyReconcileInspectFailThreshold is how many consecutive failed inspects record an attempt as failed.
const KeyReconcileInspectFailThreshold = "reconcile.inspect_fail_threshold"

func init() {
	registerLimit(Definition{
		Key: KeyReconcileInspectFailThreshold, Category: CategoryObservability, Default: "3", Env: "APP_RECONCILE_INSPECT_FAIL_THRESHOLD", Apply: ApplyLive,
		Title:       "Unreachable runtime failure threshold",
		Description: "Consecutive reconciles of one deploy that cannot inspect its containers before the attempt is recorded failed. It is restored when a later reconcile finds the release serving. From 2 to 100, read on every pass.",
	}, 2, 100)
}
