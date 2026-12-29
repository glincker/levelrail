package runtimesettings

// Caps and parallelism of one dashboard bucket copy run.
const (
	KeyBucketCopyMaxObjectBytes = "bucket_copy.max_object_bytes"
	KeyBucketCopyMaxTotalBytes  = "bucket_copy.max_total_bytes"
	KeyBucketCopyWorkers        = "bucket_copy.workers"
)

func init() {
	// ref: 1028f6b2da1c
	registerLimit(Definition{
		Key: KeyBucketCopyMaxObjectBytes, Category: CategoryRetention, Default: "536870912", Env: "APP_BUCKET_COPY_MAX_OBJECT_BYTES", Apply: ApplyLive,
		Title:       "Largest object a dashboard bucket copy writes",
		Description: "Objects above this size are left out, from 1 KiB to 5 GiB. Each one is held on local disk while it is copied.",
	}, 1<<10, 5<<30)
	registerLimit(Definition{
		Key: KeyBucketCopyMaxTotalBytes, Category: CategoryRetention, Default: "5368709120", Env: "APP_BUCKET_COPY_MAX_TOTAL_BYTES", Apply: ApplyLive,
		Title:       "Most data one dashboard bucket copy run writes",
		Description: "A run stops writing at this many bytes, from 1 KiB to 1 TiB. Copying again continues with the rest.",
	}, 1<<10, 1<<40)
	registerLimit(Definition{
		Key: KeyBucketCopyWorkers, Category: CategoryRetention, Default: "4", Env: "APP_BUCKET_COPY_WORKERS", Apply: ApplyLive,
		Title:       "Objects a dashboard bucket copy moves at once",
		Description: "From 1 to 32. Each one can hold an object of the largest size on local disk.",
	}, 1, 32)
}
