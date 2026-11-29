package runtimesettings

import "time"

// KeyPipelineStreamPoll is how often a pipeline run stream re-reads the store.
const KeyPipelineStreamPoll = "pipelines.stream_poll"

// Bounds and default of KeyPipelineStreamPoll.
const (
	PipelineStreamPollFloor   = 100 * time.Millisecond
	PipelineStreamPollCeil    = 30 * time.Second
	PipelineStreamPollDefault = 500 * time.Millisecond
)

func init() {
	Register(Definition{
		Key: KeyPipelineStreamPoll, Category: CategoryObservability, Kind: KindDuration, Default: PipelineStreamPollDefault.String(), Env: "APP_PIPELINE_STREAM_POLL", Apply: ApplyLive,
		CheckValue: durationRangeCheck(PipelineStreamPollFloor, PipelineStreamPollCeil),
		Title:      "Pipeline stream: poll interval", Description: "How often a pipeline run log stream checks for new lines and status changes, from 100ms to 30s. Applies to streams opened after the change.",
	})
}
