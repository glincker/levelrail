package runtimesettings

import "time"

// Keys for the execution trace kept while looking for the cause of slow requests.
const (
	KeyFlightRecorderEnabled     = "observability.flight_recorder_enabled"
	KeyFlightRecorderMaxMB       = "observability.flight_recorder_max_mb"
	KeyFlightRecorderMinInterval = "observability.flight_recorder_min_interval"
)

func init() {
	// ref: 57a53f0c5b4d
	Register(Definition{
		Key: KeyFlightRecorderEnabled, Category: CategoryObservability, Kind: KindBool, Default: "false", Env: "APP_FLIGHT_RECORDER_ENABLED", Apply: ApplyLive,
		Title:       "Slow request flight recorder",
		Description: "Keeps a short rolling execution trace and saves it in memory when an API request crosses the slow threshold. Instance admins get it in the diagnostics bundle. Off by default: a trace can hold internal names and strings.",
	})
	Register(Definition{
		Key: KeyFlightRecorderMaxMB, Category: CategoryObservability, Kind: KindInt, Default: "8", Env: "APP_FLIGHT_RECORDER_MAX_MB", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 64),
		Title:       "Flight recorder size cap",
		Description: "Largest saved trace in MB, from 1 to 64. A bigger snapshot is discarded. A saved change applies when the recorder next starts.",
	})
	Register(Definition{
		Key: KeyFlightRecorderMinInterval, Category: CategoryObservability, Kind: KindDuration, Default: "1m", Env: "APP_FLIGHT_RECORDER_MIN_INTERVAL", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(time.Second, 24*time.Hour),
		Title:       "Flight recorder save interval",
		Description: "Shortest time between two saved traces, from 1 second to 24 hours, so a burst of slow requests does not keep rewriting the trace.",
	})
}
