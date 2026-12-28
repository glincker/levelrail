package runtimesettings

// KeyAttentionFeedCacheSeconds is how long one caller's Status feed is reused.
const KeyAttentionFeedCacheSeconds = "dashboards.attention_feed_cache_seconds"

func init() {
	// ref: b00d664f0b35
	registerLimit(Definition{
		Key: KeyAttentionFeedCacheSeconds, Category: CategoryObservability, Default: "5",
		Env: "APP_ATTENTION_FEED_CACHE_SECONDS", Apply: ApplyLive,
		Title:       "Status feed cache (seconds)",
		Description: "Seconds one signed in caller's Status items are reused, so several open tabs compute them once. From 0 to 60; 0 computes on every request. The next request uses a changed value.",
	}, 0, 60)
}
