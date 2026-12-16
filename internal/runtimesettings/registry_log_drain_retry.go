package runtimesettings

import "time"

// Keys of the bulk retry of a search-engine log drain.
const (
	KeyLogDrainRetryAttempts = "logs.drain_retry_attempts"
	KeyLogDrainRetryBackoff  = "logs.drain_retry_backoff"
)

func init() {
	Register(Definition{
		Key: KeyLogDrainRetryAttempts, Category: CategoryObservability, Kind: KindInt, Default: "4", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 10),
		Title:       "Log drain send attempts",
		Description: "How many times a batch is sent to an Elasticsearch or OpenSearch log drain before it is dropped. From 1 to 10; the first send counts.",
	})
	Register(Definition{
		Key: KeyLogDrainRetryBackoff, Category: CategoryObservability, Kind: KindDuration, Default: "500ms", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(50*time.Millisecond, time.Minute),
		Title:       "Log drain retry delay",
		Description: "First wait before a failed Elasticsearch or OpenSearch log drain batch is sent again; it doubles on each retry.",
	})
}
