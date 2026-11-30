package runtimesettings

import "time"

// KeyReconcileResyncSeconds is the safety-net interval between full reconcile passes.
const KeyReconcileResyncSeconds = "reconcile.resync_seconds"

func init() {
	registerLimit(Definition{
		Key: KeyReconcileResyncSeconds, Category: CategoryObservability, Default: "30", Env: "APP_RECONCILE_RESYNC_SECONDS", Apply: ApplyLive,
		Title:       "Reconcile resync interval",
		Description: "Seconds between full reconcile passes that catch any event the stream missed. From 5 to 3600. Takes effect at the next resync tick.",
	}, 5, 3600)
}

// KeyReconcileLagWarnSeconds is how long a desired change may wait before a reconciler counts as lagging.
const KeyReconcileLagWarnSeconds = "reconcile.lag_warn_seconds"

func init() {
	registerLimit(Definition{
		Key: KeyReconcileLagWarnSeconds, Category: CategoryObservability, Default: "120", Env: "APP_RECONCILE_LAG_WARN_SECONDS", Apply: ApplyLive,
		Title:       "Reconciler lag warning",
		Description: "Seconds a desired change may wait for a successful reconcile before the doctor reports that reconciler as lagging. From 10 to 86400. Read on every check.",
	}, 10, 86400)
}

// KeyReconcileStatusTimeout bounds the status write after a reconcile, apart from its own time limit.
const KeyReconcileStatusTimeout = "reconcile.status_timeout"

func init() {
	Register(Definition{
		Key: KeyReconcileStatusTimeout, Category: CategoryObservability, Kind: KindDuration, Default: "5s",
		Env: "APP_RECONCILE_STATUS_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, time.Minute),
		Title:       "Reconcile status write timeout",
		Description: "How long writing an app's reconcile status may take after the reconcile runs, from 1s to 1m. Kept apart from the reconcile's own time limit so a reconcile that timed out still records why. The next status write uses a changed value.",
	})
}
