package runtimesettings

import "time"

// Keys of the pacing of a resend of missed lines to a log drain.
const (
	KeyLogDrainResendPause    = "logs.drain_resend_pause"
	KeyLogDrainResendMaxLines = "logs.drain_resend_max_lines"
)

func init() {
	// ref: 7d35adfb929f
	Register(Definition{
		Key: KeyLogDrainResendPause, Category: CategoryObservability, Kind: KindDuration, Default: "200ms", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(10*time.Millisecond, time.Minute),
		Title:       "Log resend pause",
		Description: "Wait between two batches when missed log lines are sent to a drain again, so the receiver is not flooded.",
	})
	Register(Definition{
		Key: KeyLogDrainResendMaxLines, Category: CategoryObservability, Kind: KindInt, Default: "100000", Apply: ApplyLive,
		CheckValue:  intRangeCheck(100, 10000000),
		Title:       "Log resend line limit",
		Description: "Most lines one resend run sends, from 100 to 10000000. The run then stops and can be continued.",
	})
}
