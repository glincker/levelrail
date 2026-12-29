package deploytrace

import (
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Wait kinds: time in a deploy where nothing was being done, only awaited.
const (
	WaitQueued    = "queued"
	WaitHeld      = "held"
	WaitDependsOn = "depends_on"
	WaitReadiness = "readiness"
	WaitStability = "stability"
	WaitDrain     = "drain"
)

// waitOrder decides which kind owns a moment covered by several waits.
var waitOrder = []string{WaitQueued, WaitHeld, WaitDependsOn, WaitReadiness, WaitStability, WaitDrain}

// SplitInput is what SplitTime reads about one deploy attempt.
type SplitInput struct {
	Steps      []store.DeployTraceStep
	QueuedAt   *time.Time
	StartedAt  time.Time
	FinishedAt *time.Time
	// Waiting is WaitQueued or WaitHeld while the attempt has not started yet.
	Waiting string
	Now     time.Time
}

// Wait is the time one kind of waiting took.
type Wait struct {
	Kind string `json:"kind"`
	MS   int64  `json:"ms"`
}

// TimeSplit divides a deploy's wall time into work, waiting and time no step
// covers. A moment with both work and a wait counts as work.
type TimeSplit struct {
	TotalMS int64 `json:"total_ms"`
	WorkMS  int64 `json:"work_ms"`
	WaitMS  int64 `json:"wait_ms"`
	OtherMS int64 `json:"other_ms"`
	// Waits is longest first.
	Waits       []Wait `json:"waits,omitempty"`
	LargestWait *Wait  `json:"largest_wait,omitempty"`
}

type interval struct {
	from, to time.Time
	kind     string // empty for work
}

// stepWaitKind classifies a trace step; ok is false for rows that only
// summarize or annotate other rows.
func stepWaitKind(step string) (kind string, ok bool) {
	// ref: b00f40cb4358
	switch step {
	case StepSummary, StepComposeService, StepImagePullLayer, StepDockerEvent:
		return "", false
	case StepDependsOn:
		return WaitDependsOn, true
	case StepReadinessProbe, StepReadinessGate:
		return WaitReadiness, true
	case StepStabilityGate:
		return WaitStability, true
	case StepDrainOld:
		return WaitDrain, true
	}
	return "", true
}

// SplitTime is pure: the same input always gives the same split.
func SplitTime(in SplitInput) TimeSplit {
	start, end := in.StartedAt, in.Now
	if in.FinishedAt != nil {
		end = *in.FinishedAt
	}
	var spans []interval
	switch {
	case in.Waiting != "":
		from := in.StartedAt
		if in.QueuedAt != nil {
			from = *in.QueuedAt
		}
		start = from
		spans = append(spans, interval{from: from, to: end, kind: in.Waiting})
	case in.QueuedAt != nil && in.QueuedAt.Before(in.StartedAt):
		start = *in.QueuedAt
		spans = append(spans, interval{from: *in.QueuedAt, to: in.StartedAt, kind: WaitQueued})
	}
	open := end
	for _, s := range in.Steps {
		kind, ok := stepWaitKind(s.Step)
		if !ok || s.StartedAt.IsZero() {
			continue
		}
		to := s.EndedAt
		if to.IsZero() {
			to = s.StartedAt.Add(time.Duration(s.DurationMS) * time.Millisecond)
			if s.Status == store.TraceStatusRunning {
				to = open
			}
		}
		if s.StartedAt.Before(start) {
			start = s.StartedAt
		}
		if to.After(end) {
			end = to
		}
		spans = append(spans, interval{from: s.StartedAt, to: to, kind: kind})
	}
	return split(spans, start, end)
}

func split(spans []interval, start, end time.Time) TimeSplit {
	if start.IsZero() || !end.After(start) {
		return TimeSplit{}
	}
	cuts := []time.Time{start, end}
	for _, s := range spans {
		for _, t := range []time.Time{s.from, s.to} {
			if t.After(start) && t.Before(end) {
				cuts = append(cuts, t)
			}
		}
	}
	slices.SortFunc(cuts, time.Time.Compare)
	var work, other time.Duration
	waits := map[string]time.Duration{}
	for i := 1; i < len(cuts); i++ {
		from, to := cuts[i-1], cuts[i]
		d := to.Sub(from)
		if d <= 0 {
			continue
		}
		busy, rank := false, -1
		for _, s := range spans {
			if s.from.After(from) || s.to.Before(to) {
				continue
			}
			if s.kind == "" {
				busy = true
				break
			}
			if r := slices.Index(waitOrder, s.kind); rank < 0 || r < rank {
				rank = r
			}
		}
		switch {
		case busy:
			work += d
		case rank >= 0:
			waits[waitOrder[rank]] += d
		default:
			other += d
		}
	}
	out := TimeSplit{TotalMS: end.Sub(start).Milliseconds(), WorkMS: work.Milliseconds(), OtherMS: other.Milliseconds()}
	for _, kind := range waitOrder {
		if ms := waits[kind].Milliseconds(); ms > 0 {
			out.Waits = append(out.Waits, Wait{Kind: kind, MS: ms})
			out.WaitMS += ms
		}
	}
	slices.SortStableFunc(out.Waits, func(a, b Wait) int { return int(b.MS - a.MS) })
	if len(out.Waits) > 0 {
		largest := out.Waits[0]
		out.LargestWait = &largest
	}
	return out
}
