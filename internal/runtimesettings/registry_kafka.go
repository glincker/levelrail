package runtimesettings

import "time"

// Keys of the Kafka topics view limits.
const (
	KeyKafkaViewTimeout        = "kafka.view_timeout"
	KeyKafkaViewMaxOutputBytes = "kafka.view_max_output_bytes"
)

func init() {
	Register(Definition{
		Key: KeyKafkaViewTimeout, Category: CategoryObservability, Kind: KindDuration, Default: "20s",
		Env: "APP_KAFKA_VIEW_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(2*time.Second, 2*time.Minute),
		Title:       "Kafka topics view timeout",
		Description: "How long each Kafka command behind the topics and consumer lag view may run, from 2s to 2m. The next request uses a changed value; the environment variable only seeds the default.",
	})
	Register(Definition{
		Key: KeyKafkaViewMaxOutputBytes, Category: CategoryObservability, Kind: KindInt, Default: "1048576",
		Env: "APP_KAFKA_VIEW_MAX_OUTPUT_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(4096, 16<<20),
		Title:       "Kafka topics view output cap (bytes)",
		Description: "The most output read from each Kafka command behind the topics and consumer lag view, from 4096 to 16777216. Past it the view shows what fit and says so. The next request uses a changed value.",
	})
}
