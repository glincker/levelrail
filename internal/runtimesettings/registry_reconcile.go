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

// Keys for reconciler backpressure; all apply on the next requeue or enqueue.
const (
	KeyReconcileRequeueMax  = "reconcile.requeue_max"
	KeyReconcileWorkers     = "reconcile.workers"
	KeyReconcileKindCap     = "reconcile.kind_cap"
	KeyReconcileRetryBudget = "reconcile.retry_budget"
)

func init() {
	Register(Definition{
		Key: KeyReconcileRequeueMax, Category: CategoryObservability, Kind: KindDuration, Default: "1m",
		Env: "APP_RECONCILE_REQUEUE_MAX", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, time.Hour),
		Title:       "Reconcile retry delay cap",
		Description: "Longest wait between retries of a controller that keeps asking to be looked at again, from 1s to 1h. Each wait is spread randomly over its upper half so failing controllers do not wake together. The next retry uses a changed value.",
	})
	registerLimit(Definition{
		Key: KeyReconcileWorkers, Category: CategoryObservability, Default: "1", Env: "APP_RECONCILE_WORKERS", Apply: ApplyLive,
		Title:       "Reconcile workers",
		Description: "How many apps may reconcile at once, from 1 to 64. Changes above 1 resize the pool live; switching between 1 and more than 1 needs a restart.",
	}, 1, 64)
	registerLimit(Definition{
		Key: KeyReconcileKindCap, Category: CategoryObservability, Default: "0", Apply: ApplyLive,
		Title:       "Reconcile workers per kind",
		Description: "Most workers one kind of controller may hold at once, from 0 to 64. 0 means no cap. Controllers over the cap wait in the queue and nothing is dropped.",
	}, 0, 64)
	registerLimit(Definition{
		Key: KeyReconcileRetryBudget, Category: CategoryObservability, Default: "10", Apply: ApplyLive,
		Title:       "Reconcile retry budget",
		Description: "Failures in a row after which a controller moves to a slow path: its retries wait the full delay cap and it runs after healthy ones until it succeeds once. From 0 to 1000; 0 turns the slow path off.",
	}, 0, 1000)
}

// Keys for the per-kind retry policy of failed reconciles; each applies on the next retry.
const (
	KeyReconcileRetryMax             = "reconcile.retry_max"
	KeyReconcileRetryBaseMS          = "reconcile.retry_base_ms"
	KeyReconcileRetryCapMS           = "reconcile.retry_cap_ms"
	KeyReconcileRetryBudgetPerMinute = "reconcile.retry_budget_per_minute"
)

func init() {
	registerLimit(Definition{
		Key: KeyReconcileRetryMax, Category: CategoryObservability, Default: "8", Apply: ApplyLive,
		Title:       "Reconcile retry limit",
		Description: "Retries of a failing controller before it parks until the next full resync instead of retrying again. From 0 to 1000; 0 turns the retry policy off.",
	}, 0, 1000)
	registerLimit(Definition{
		Key: KeyReconcileRetryBaseMS, Category: CategoryObservability, Default: "500", Apply: ApplyLive,
		Title:       "Reconcile retry base delay",
		Description: "Milliseconds before the first retry of a failed reconcile, doubled for each further failure up to the retry cap and spread randomly over its upper half. From 10 to 600000.",
	}, 10, 600000)
	registerLimit(Definition{
		Key: KeyReconcileRetryCapMS, Category: CategoryObservability, Default: "60000", Apply: ApplyLive,
		Title:       "Reconcile retry delay cap",
		Description: "Longest wait in milliseconds between retries of a failed reconcile. From 100 to 3600000.",
	}, 100, 3600000)
	registerLimit(Definition{
		Key: KeyReconcileRetryBudgetPerMinute, Category: CategoryObservability, Default: "120", Apply: ApplyLive,
		Title:       "Reconcile retries per minute per kind",
		Description: "Most retries one kind of controller may spend in a minute; a failing controller over the budget parks until the next full resync. From 0 to 100000; 0 means no rate budget.",
	}, 0, 100000)
}
