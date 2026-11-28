package fakedriver

import "github.com/glincker/levelrail/internal/build/driverpb"

// StageStart is a stage start frame.
func StageStart(stage string) *driverpb.BuildEvent {
	return &driverpb.BuildEvent{Event: &driverpb.BuildEvent_StageEvent{StageEvent: &driverpb.StageEvent{
		Stage: stage, Label: stage, Phase: driverpb.Phase_PHASE_START,
	}}}
}

// StageEnd is a stage end frame; a non-empty errMsg marks the stage failed.
func StageEnd(stage, errMsg string) *driverpb.BuildEvent {
	return &driverpb.BuildEvent{Event: &driverpb.BuildEvent_StageEvent{StageEvent: &driverpb.StageEvent{
		Stage: stage, Label: stage, Phase: driverpb.Phase_PHASE_END, Error: errMsg,
	}}}
}

// CacheFrame is a cache verdict frame for a stage.
func CacheFrame(stage string, state driverpb.CacheState) *driverpb.BuildEvent {
	return &driverpb.BuildEvent{Event: &driverpb.BuildEvent_CacheEvent{CacheEvent: &driverpb.CacheEvent{Stage: stage, State: state}}}
}

// LogLine is a log frame; stream is "stdout" or "stderr".
func LogLine(stage, stream, text string) *driverpb.BuildEvent {
	s := driverpb.LogStream_LOG_STREAM_STDOUT
	if stream == "stderr" {
		s = driverpb.LogStream_LOG_STREAM_STDERR
	}
	return &driverpb.BuildEvent{Event: &driverpb.BuildEvent_Log{Log: &driverpb.LogEvent{Stage: stage, Stream: s, Data: []byte(text)}}}
}

// DoneFrame is a successful terminal frame for tag.
func DoneFrame(tag string) *driverpb.BuildEvent {
	return &driverpb.BuildEvent{Event: &driverpb.BuildEvent_Done{Done: &driverpb.Done{
		ImageRef: tag, Digest: FixedDigest, SizeBytes: 1234, DurationMs: 5,
	}}}
}

// FailureFrame is a failing terminal frame.
func FailureFrame(code driverpb.FailureCode, msg string, retryable bool) *driverpb.BuildEvent {
	return &driverpb.BuildEvent{Event: &driverpb.BuildEvent_Failure{Failure: &driverpb.Failure{Code: code, Message: msg, Retryable: retryable}}}
}

// SuccessSteps is the stage sequence of a normal successful build.
func SuccessSteps() []*driverpb.BuildEvent {
	return []*driverpb.BuildEvent{
		StageStart("source"),
		LogLine("source", "stdout", "fetching context\n"),
		StageEnd("source", ""),
		StageStart("install"),
		CacheFrame("install", driverpb.CacheState_CACHE_STATE_HIT),
		LogLine("install", "stdout", "using cached dependencies\n"),
		StageEnd("install", ""),
		StageStart("build"),
		CacheFrame("build", driverpb.CacheState_CACHE_STATE_MISS),
		LogLine("build", "stderr", "warning: slow step\n"),
		StageEnd("build", ""),
		StageStart("export"),
		StageEnd("export", ""),
	}
}

// SlowSteps is a long build that spends its time in the build stage.
func SlowSteps() []*driverpb.BuildEvent {
	steps := []*driverpb.BuildEvent{StageStart("source"), StageEnd("source", ""), StageStart("build")}
	for range 200 {
		steps = append(steps, LogLine("build", "stdout", "compiling\n"))
	}
	return append(steps, StageEnd("build", ""))
}
