package runtimesettings

// Keys of the per-bucket lifecycle rules.
const (
	KeyBucketLifecycleInterval = "bucket_lifecycle.sweep_interval_minutes"
	KeyBucketLifecycleBatch    = "bucket_lifecycle.batch_size"
	KeyBucketLifecycleMaxRules = "bucket_lifecycle.max_rules"
	BucketLifecycleIntervalDef = 60
	BucketLifecycleBatchDef    = 500
	BucketLifecycleMaxRulesDef = 20
)

func init() {
	// ref: 18f714c39999
	cat := CategoryObservability
	registerLimit(Definition{
		Key: KeyBucketLifecycleInterval, Category: cat, Default: "60", Env: "APP_BUCKET_LIFECYCLE_SWEEP_INTERVAL_MINUTES", Apply: ApplyLive,
		Title:       "Bucket lifecycle sweep interval",
		Description: "Minutes between passes that expire bucket objects by lifecycle rule. From 1 to 1440.",
	}, 1, 1440)
	registerLimit(Definition{
		Key: KeyBucketLifecycleBatch, Category: cat, Default: "500", Env: "APP_BUCKET_LIFECYCLE_BATCH_SIZE", Apply: ApplyLive,
		Title:       "Bucket lifecycle batch size",
		Description: "Most objects one lifecycle rule deletes in a single pass; the rest waits for the next pass. From 1 to 10000.",
	}, 1, 10000)
	registerLimit(Definition{
		Key: KeyBucketLifecycleMaxRules, Category: cat, Default: "20", Env: "APP_BUCKET_LIFECYCLE_MAX_RULES", Apply: ApplyLive,
		Title:       "Bucket lifecycle rules per bucket",
		Description: "Most lifecycle rules one storage bucket may have. From 1 to 100.",
	}, 1, 100)
}
