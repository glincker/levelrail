package attention

// Kinds of background work whose last run failed.
const (
	KindSleepScheduleFailing = "sleep_schedule_failing"
	KindBucketWebhookFailing = "bucket_webhook_failing"
	KindAutoPromoteFailed    = "auto_promote_failed"
	KindRestoreFailed        = "restore_failed"
	KindMoveFailed           = "move_failed"
	KindBucketExpiryFailing  = "bucket_expiry_failing"
	KindPipelineSyncFailing  = "pipeline_sync_failing"
	KindDDNSFailing          = "ddns_failing"
)

// ref: 61027c97bda4
