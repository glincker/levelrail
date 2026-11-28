// Package drivertest holds the conformance suite every build driver must pass
// and validators for recorded driver event streams.
package drivertest

import (
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/build/driverpb"
	"github.com/glincker/levelrail/internal/deploytrace"
)

func rank(stage string) int {
	for i, s := range deploytrace.StageOrder {
		if s == stage {
			return i
		}
	}
	return -1
}

// stageBook tracks which stages started and ended and enforces their order.
type stageBook struct {
	started, ended map[string]bool
	maxRank        int
}

func newStageBook() *stageBook {
	return &stageBook{started: map[string]bool{}, ended: map[string]bool{}, maxRank: -1}
}

func (b *stageBook) start(stage string) error {
	r := rank(stage)
	if r < 0 {
		return fmt.Errorf("stage %q is not one of %v", stage, deploytrace.StageOrder)
	}
	if b.started[stage] {
		return fmt.Errorf("stage %q started twice", stage)
	}
	if r < b.maxRank {
		return fmt.Errorf("stage %q started out of order", stage)
	}
	b.maxRank = r
	b.started[stage] = true
	return nil
}

func (b *stageBook) end(stage string) error {
	if !b.started[stage] {
		return fmt.Errorf("stage %q ended without starting", stage)
	}
	if b.ended[stage] {
		return fmt.Errorf("stage %q ended twice", stage)
	}
	b.ended[stage] = true
	return nil
}

func (b *stageBook) known(stage, what string) error {
	if stage == "" {
		return fmt.Errorf("%s has no stage id", what)
	}
	if !b.started[stage] {
		return fmt.Errorf("%s names stage %q that never started", what, stage)
	}
	return nil
}

func (b *stageBook) unfinished() []string {
	var out []string
	for s := range b.started {
		if !b.ended[s] {
			out = append(out, s)
		}
	}
	return out
}

// ValidateProgress checks the ProgressEvents of a successful build against the stage, log and cache rules.
func ValidateProgress(events []build.ProgressEvent, caps build.DriverCapabilities) error {
	b := newStageBook()
	for i, ev := range events {
		where := fmt.Sprintf("event %d", i)
		switch {
		case ev.Log != "":
			if err := b.known(ev.Stage, where+" log"); err != nil {
				return err
			}
			if ev.Stream != "stdout" && ev.Stream != "stderr" {
				return fmt.Errorf("%s log stream %q is not stdout or stderr", where, ev.Stream)
			}
			if strings.TrimSpace(ev.Log) == "" {
				return fmt.Errorf("%s log is blank", where)
			}
		case ev.Completed:
			if err := b.end(ev.Stage); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			if err := checkCache(ev, caps, b, where); err != nil {
				return err
			}
		case ev.CacheState != "" || ev.CacheWarning != "":
			if err := b.known(ev.Stage, where+" cache event"); err != nil {
				return err
			}
			if err := checkCache(ev, caps, b, where); err != nil {
				return err
			}
		default:
			if err := b.start(ev.Stage); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
		}
	}
	if left := b.unfinished(); len(left) > 0 {
		return fmt.Errorf("stages never ended: %v", left)
	}
	if len(b.started) == 0 {
		return fmt.Errorf("no stage events")
	}
	return nil
}

func checkCache(ev build.ProgressEvent, caps build.DriverCapabilities, b *stageBook, where string) error {
	if ev.CacheState == "" {
		return nil
	}
	if !caps.PerStageCache && ev.CacheState != build.CacheStateUnknown {
		return fmt.Errorf("%s reports cache %q but the driver declared no per-stage cache", where, ev.CacheState)
	}
	return b.known(ev.Stage, where+" cache state")
}

// ValidateStream checks a raw driver event stream: stage pairing and order,
// stage ids on logs and cache events, and exactly one terminal frame, last.
func ValidateStream(events []*driverpb.BuildEvent) error {
	b := newStageBook()
	terminals := 0
	failed := false
	for i, ev := range events {
		where := fmt.Sprintf("frame %d", i)
		if terminals > 0 {
			return fmt.Errorf("%s arrives after the terminal frame", where)
		}
		switch v := ev.GetEvent().(type) {
		case *driverpb.BuildEvent_StageEvent:
			s := v.StageEvent
			var err error
			switch s.GetPhase() {
			case driverpb.Phase_PHASE_START:
				err = b.start(s.GetStage())
			case driverpb.Phase_PHASE_END:
				err = b.end(s.GetStage())
			default:
				err = fmt.Errorf("stage event has no phase")
			}
			if err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
		case *driverpb.BuildEvent_CacheEvent:
			if err := b.known(v.CacheEvent.GetStage(), where+" cache event"); err != nil {
				return err
			}
			if v.CacheEvent.GetState() == driverpb.CacheState_CACHE_STATE_UNSPECIFIED {
				return fmt.Errorf("%s cache event has no state", where)
			}
		case *driverpb.BuildEvent_Log:
			if err := b.known(v.Log.GetStage(), where+" log"); err != nil {
				return err
			}
			if v.Log.GetStream() == driverpb.LogStream_LOG_STREAM_UNSPECIFIED {
				return fmt.Errorf("%s log has no stream", where)
			}
		case *driverpb.BuildEvent_ImageChunk:
		case *driverpb.BuildEvent_Done:
			terminals++
		case *driverpb.BuildEvent_Failure:
			terminals++
			failed = true
		default:
			return fmt.Errorf("%s carries no event", where)
		}
	}
	if terminals != 1 {
		return fmt.Errorf("stream has %d terminal frames, want exactly 1", terminals)
	}
	if left := b.unfinished(); len(left) > 0 && !failed {
		return fmt.Errorf("stages never ended before done: %v", left)
	}
	return nil
}
