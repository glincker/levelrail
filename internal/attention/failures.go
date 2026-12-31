package attention

// Kinds of background work whose last run failed.
const (
	KindSleepScheduleFailing = "sleep_schedule_failing"
	KindBucketWebhookFailing = "bucket_webhook_failing"
	KindAutoPromoteFailed    = "auto_promote_failed"
	KindRestoreFailed        = "restore_failed"
	KindMoveFailed           = "move_failed"
)

// ref: 61027c97bda4
