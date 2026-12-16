package runtimesettings

// Keys of the signed storage bucket webhooks.
const (
	KeyBucketWebhookMaxAttempts   = "bucket_webhooks.max_attempts"
	KeyBucketWebhookTimeout       = "bucket_webhooks.timeout_seconds"
	KeyBucketWebhookRetryBase     = "bucket_webhooks.retry_base_seconds"
	KeyBucketWebhookPerBucket     = "bucket_webhooks.per_bucket_max"
	KeyBucketWebhookLogKeep       = "bucket_webhooks.log_keep"
	KeyBucketWebhookWatchMax      = "bucket_webhooks.upload_watch_max"
	KeyBucketWebhookWatchSecs     = "bucket_webhooks.upload_watch_seconds"
	KeyBucketWebhookWatchHeadSecs = "bucket_webhooks.upload_watch_head_timeout_seconds"
	KeyBucketWebhookWatchTotal    = "bucket_webhooks.upload_watch_total_max"
	KeyBucketWebhookWatchHours    = "bucket_webhooks.upload_watch_max_hours"
	BucketWebhookWatchHeadSecsDef = 5
	BucketWebhookWatchTotalDef    = 20000
	BucketWebhookWatchHoursDef    = 24
	BucketWebhookMaxAttemptsDef   = 5
	BucketWebhookTimeoutDef       = 10
	BucketWebhookRetryBaseDef     = 30
	BucketWebhookPerBucketDef     = 10
	BucketWebhookLogKeepDef       = 50
	BucketWebhookWatchMaxDef      = 1000
	BucketWebhookWatchSecsDef     = 30
)

func init() {
	// ref: ebb37ff940fb
	cat := CategoryObservability
	registerLimit(Definition{
		Key: KeyBucketWebhookMaxAttempts, Category: cat, Default: "5", Env: "APP_BUCKET_WEBHOOK_MAX_ATTEMPTS", Apply: ApplyLive,
		Title:       "Bucket webhook delivery attempts",
		Description: "Times one bucket event is tried against a webhook before it is marked failed. From 1 to 20.",
	}, 1, 20)
	registerLimit(Definition{
		Key: KeyBucketWebhookTimeout, Category: cat, Default: "10", Env: "APP_BUCKET_WEBHOOK_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Bucket webhook request timeout",
		Description: "Seconds a receiver may take to answer one bucket webhook request. From 1 to 60.",
	}, 1, 60)
	registerLimit(Definition{
		Key: KeyBucketWebhookRetryBase, Category: cat, Default: "30", Env: "APP_BUCKET_WEBHOOK_RETRY_BASE_SECONDS", Apply: ApplyLive,
		Title:       "Bucket webhook retry delay",
		Description: "Seconds before the first retry of a failed bucket webhook delivery; each further retry waits longer. From 1 to 3600.",
	}, 1, 3600)
	registerLimit(Definition{
		Key: KeyBucketWebhookPerBucket, Category: cat, Default: "10", Env: "APP_BUCKET_WEBHOOK_PER_BUCKET_MAX", Apply: ApplyLive,
		Title:       "Bucket webhooks per bucket",
		Description: "Most webhooks one storage bucket may have. From 1 to 100.",
	}, 1, 100)
	registerLimit(Definition{
		Key: KeyBucketWebhookLogKeep, Category: cat, Default: "50", Env: "APP_BUCKET_WEBHOOK_LOG_KEEP", Apply: ApplyLive,
		Title:       "Bucket webhook delivery log size",
		Description: "Settled deliveries kept per webhook in its log. From 10 to 1000.",
	}, 10, 1000)
	registerLimit(Definition{
		Key: KeyBucketWebhookWatchMax, Category: cat, Default: "1000", Env: "APP_BUCKET_WEBHOOK_UPLOAD_WATCH_MAX", Apply: ApplyLive,
		Title:       "Presigned upload watches per bucket",
		Description: "Presigned upload URLs watched per bucket so uploads through them raise the object created event; the oldest watch is dropped over the cap. From 10 to 100000.",
	}, 10, 100000)
	registerLimit(Definition{
		Key: KeyBucketWebhookWatchSecs, Category: cat, Default: "30", Env: "APP_BUCKET_WEBHOOK_UPLOAD_WATCH_SECONDS", Apply: ApplyLive,
		Title:       "Presigned upload check interval",
		Description: "Seconds between checks for objects uploaded through presigned URLs. From 5 to 3600.",
	}, 5, 3600)
	registerLimit(Definition{
		Key: KeyBucketWebhookWatchHeadSecs, Category: cat, Default: "5", Env: "APP_BUCKET_WEBHOOK_UPLOAD_WATCH_HEAD_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Presigned upload check timeout",
		Description: "Seconds one object check of a presigned upload may take before it is given up for this pass. From 1 to 60.",
	}, 1, 60)
	registerLimit(Definition{
		Key: KeyBucketWebhookWatchTotal, Category: cat, Default: "20000", Env: "APP_BUCKET_WEBHOOK_UPLOAD_WATCH_TOTAL_MAX", Apply: ApplyLive,
		Title:       "Presigned upload watches in total",
		Description: "Presigned upload URLs watched across all buckets; the oldest watch is dropped over the cap. From 100 to 1000000.",
	}, 100, 1000000)
	registerLimit(Definition{
		Key: KeyBucketWebhookWatchHours, Category: cat, Default: "24", Env: "APP_BUCKET_WEBHOOK_UPLOAD_WATCH_MAX_HOURS", Apply: ApplyLive,
		Title:       "Presigned upload watch lifetime",
		Description: "Most hours one presigned upload URL is watched, even if the URL stays valid longer. From 1 to 168.",
	}, 1, 168)
}
