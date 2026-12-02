package runtimesettings

import "time"

// Keys of the Kafka topics view limits.
const (
	KeyKafkaViewTimeout        = "kafka.view_timeout"
	KeyKafkaViewCacheSeconds   = "kafka.view_cache_seconds"
	KeyKafkaViewMaxOutputBytes = "kafka.view_max_output_bytes"
)

func init() {
	Register(Definition{
		Key: KeyKafkaViewTimeout, Category: CategoryObservability, Kind: KindDuration, Default: "30s",
		Env: "APP_KAFKA_VIEW_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(2*time.Second, 2*time.Minute),
		Title:       "Kafka topics view timeout",
		Description: "How long each Kafka command behind the topics and consumer lag view may run, from 2s to 2m. The two commands run side by side, each with its own timeout, so a slow single core host needs the default or more. The next request uses a changed value; the environment variable only seeds the default.",
	})
	Register(Definition{
		Key: KeyKafkaViewMaxOutputBytes, Category: CategoryObservability, Kind: KindInt, Default: "1048576",
		Env: "APP_KAFKA_VIEW_MAX_OUTPUT_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(4096, 16<<20),
		Title:       "Kafka topics view output cap (bytes)",
		Description: "The most output read from each Kafka command behind the topics and consumer lag view, from 4096 to 16777216. Past it the view shows what fit and says so. The next request uses a changed value.",
	})
	Register(Definition{
		Key: KeyKafkaViewCacheSeconds, Category: CategoryObservability, Kind: KindInt, Default: "15",
		Env: "APP_KAFKA_VIEW_CACHE_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 300),
		Title:       "Kafka topics view cache (seconds)",
		Description: "How long the last good topics and consumer lag result is reused per app, from 0 to 300. 0 reads the cluster on every request. The next request uses a changed value.",
	})
}
