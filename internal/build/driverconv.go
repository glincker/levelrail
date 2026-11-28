package build

import (
	"github.com/glincker/levelrail/internal/build/driverpb"
)

// ProgressToProto converts a ProgressEvent into driver wire events, the inverse of ProgressFromProto.
func ProgressToProto(buildID string, ev ProgressEvent) []*driverpb.BuildEvent {
	wrap := func(f func(*driverpb.BuildEvent)) *driverpb.BuildEvent {
		out := &driverpb.BuildEvent{BuildId: buildID}
		f(out)
		return out
	}
	if ev.Log != "" {
		return []*driverpb.BuildEvent{wrap(func(e *driverpb.BuildEvent) {
			e.Event = &driverpb.BuildEvent_Log{Log: &driverpb.LogEvent{
				Stage: ev.Stage, Stream: streamToProto(ev.Stream), Data: []byte(ev.Log),
			}}
		})}
	}
	phase := driverpb.Phase_PHASE_START
	if ev.Completed || ev.Error != "" {
		phase = driverpb.Phase_PHASE_END
	}
	out := []*driverpb.BuildEvent{wrap(func(e *driverpb.BuildEvent) {
		e.Event = &driverpb.BuildEvent_StageEvent{StageEvent: &driverpb.StageEvent{
			Stage: ev.Stage, Label: ev.StageLabel, Phase: phase, Error: ev.Error, Step: ev.Step,
		}}
	})}
	state := ev.CacheState
	if state == "" && ev.Cached {
		state = CacheStateHit
	}
	if state != "" || ev.CacheWarning != "" {
		out = append(out, wrap(func(e *driverpb.BuildEvent) {
			e.Event = &driverpb.BuildEvent_CacheEvent{CacheEvent: &driverpb.CacheEvent{
				Stage: ev.Stage, State: cacheToProto(state), Warning: ev.CacheWarning,
			}}
		}))
	}
	return out
}

// ProgressFromProto converts a driver wire event into a ProgressEvent. It
// reports false for frames that carry no progress (image data, terminal frames).
func ProgressFromProto(ev *driverpb.BuildEvent) (ProgressEvent, bool) {
	switch v := ev.GetEvent().(type) {
	case *driverpb.BuildEvent_StageEvent:
		s := v.StageEvent
		step := s.GetStep()
		if step == "" {
			step = s.GetStage()
		}
		return ProgressEvent{
			Step: step, Stage: s.GetStage(), StageLabel: s.GetLabel(),
			Completed: s.GetPhase() == driverpb.Phase_PHASE_END, Error: s.GetError(),
		}, true
	case *driverpb.BuildEvent_CacheEvent:
		c := v.CacheEvent
		state := cacheFromProto(c.GetState())
		return ProgressEvent{
			Step: c.GetStage(), Stage: c.GetStage(), CacheState: state,
			Cached: state == CacheStateHit, CacheWarning: c.GetWarning(),
		}, true
	case *driverpb.BuildEvent_Log:
		l := v.Log
		return ProgressEvent{
			Step: l.GetStage(), Stage: l.GetStage(), Log: string(l.GetData()), Stream: streamFromProto(l.GetStream()),
		}, true
	}
	return ProgressEvent{}, false
}

func streamToProto(s string) driverpb.LogStream {
	switch s {
	case "stderr":
		return driverpb.LogStream_LOG_STREAM_STDERR
	case "stdout":
		return driverpb.LogStream_LOG_STREAM_STDOUT
	}
	return driverpb.LogStream_LOG_STREAM_UNSPECIFIED
}

func streamFromProto(s driverpb.LogStream) string {
	if s == driverpb.LogStream_LOG_STREAM_STDERR {
		return "stderr"
	}
	return "stdout"
}

func cacheToProto(s string) driverpb.CacheState {
	switch s {
	case CacheStateHit:
		return driverpb.CacheState_CACHE_STATE_HIT
	case CacheStateMiss:
		return driverpb.CacheState_CACHE_STATE_MISS
	case CacheStatePartial:
		return driverpb.CacheState_CACHE_STATE_PARTIAL
	case CacheStateUnknown:
		return driverpb.CacheState_CACHE_STATE_UNKNOWN
	}
	return driverpb.CacheState_CACHE_STATE_UNSPECIFIED
}

func cacheFromProto(s driverpb.CacheState) string {
	switch s {
	case driverpb.CacheState_CACHE_STATE_HIT:
		return CacheStateHit
	case driverpb.CacheState_CACHE_STATE_MISS:
		return CacheStateMiss
	case driverpb.CacheState_CACHE_STATE_PARTIAL:
		return CacheStatePartial
	}
	return CacheStateUnknown
}
