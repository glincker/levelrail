package runtimesettings

// Keys of the signed storage bucket webhooks.
const (
	KeyBucketWebhookMaxAttempts = "bucket_webhooks.max_attempts"
	KeyBucketWebhookTimeout     = "bucket_webhooks.timeout_seconds"
	KeyBucketWebhookRetryBase   = "bucket_webhooks.retry_base_seconds"
	KeyBucketWebhookPerBucket   = "bucket_webhooks.per_bucket_max"
	KeyBucketWebhookLogKeep     = "bucket_webhooks.log_keep"
	BucketWebhookMaxAttemptsDef = 5
	BucketWebhookTimeoutDef     = 10
	BucketWebhookRetryBaseDef   = 30
	BucketWebhookPerBucketDef   = 10
	BucketWebhookLogKeepDef     = 50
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
}
