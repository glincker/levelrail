package alerting

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

// backtestTick is the pace of the live alert loop, so a replay sees the same readings.
const backtestTick = 30 * time.Second

// replayChunk is how much one read asks for. The store answers longer ranges with coarser averages.
const replayChunk = 24 * time.Hour

// ErrNotReplayable means the rule does not compare one stored metric with a limit.
var ErrNotReplayable = errors.New("alerting: this rule cannot be tested on past data")

// Limit is the part of a threshold rule a backtest changes.
type Limit struct {
	Threshold   float64
	ForDuration time.Duration
}

// RuleLimit is the limit r has now.
func RuleLimit(r Rule) Limit { return Limit{Threshold: r.Threshold, ForDuration: r.ForDuration} }

// ReplayFiring is one time a replayed rule fired. Until is nil while it still fired at the end.
type ReplayFiring struct {
	At    time.Time
	Until *time.Time
	Peak  float64
	// Lost means it ended because the readings stopped, not because the value went back.
	Lost bool
}

// ReplaySeries is the stored readings of one rule's metric.
type ReplaySeries struct {
	From, To time.Time
	Points   []telemetry.Sample
	// Resolution is the width of the widest averaged point, zero when every point is an original reading.
	Resolution time.Duration
	// widths holds the time each point stands for, zero for an original reading.
	widths []time.Duration
}

// Replayable reports whether r can be tested on past data.
func Replayable(r Rule) bool {
	// ref: 1bf53f8923d9
	return r.Kind == KindThreshold && r.Metric != "" && !IsRequestSignal(r.Metric) && r.ResourceID != "" && r.ResourceID != DefaultRuleResource
}

// LoadReplaySeries reads the metric r watches, the same series the live engine reads.
func LoadReplaySeries(ctx context.Context, source MetricsSource, r Rule, from, to time.Time) (ReplaySeries, error) {
	if !Replayable(r) {
		return ReplaySeries{}, ErrNotReplayable
	}
	out := ReplaySeries{From: from.Truncate(time.Second), To: to.Truncate(time.Second)}
	// The extra lookback gives the first tick the readings it would have had.
	start := out.From.Add(-sampleLookback())
	for !start.After(out.To) {
		// Whole hours keep an averaged point out of two reads.
		next := start.Truncate(time.Hour).Add(replayChunk)
		end := next.Add(-time.Second)
		if end.After(out.To) {
			end = out.To
		}
		points, err := queryReplay(ctx, source, r, start, end)
		if err != nil {
			return ReplaySeries{}, fmt.Errorf("alerting: replay rule %q: %w", r.ID, err)
		}
		out.Points = append(out.Points, points...)
		start = next
	}
	out.widths = pointWidths(out.Points)
	for _, w := range out.widths {
		out.Resolution = max(out.Resolution, w)
	}
	return out, nil
}

func queryReplay(ctx context.Context, source MetricsSource, r Rule, from, to time.Time) ([]telemetry.Sample, error) {
	if r.Metric != memoryUsageMetric {
		return source.QueryMetrics(ctx, r.ResourceID, r.Metric, from, to)
	}
	worst, err := telemetry.QueryWorstReplica(ctx, source, r.ResourceID, r.Metric, telemetry.MaxReplicaSeries, from, to)
	return worst.Samples, err
}

// pointWidths finds the width of each point. The store averages per minute, and per hour on whole hours, so a
// point on the hour with no other in the hour after it is read as an hour.
func pointWidths(points []telemetry.Sample) []time.Duration {
	out := make([]time.Duration, len(points))
	for i, p := range points {
		if p.Count == 0 {
			continue
		}
		out[i] = time.Minute
		alone := i+1 == len(points) || points[i+1].Timestamp.Sub(p.Timestamp) >= time.Hour
		if alone && p.Timestamp.Unix()%int64(time.Hour/time.Second) == 0 {
			out[i] = time.Hour
		}
	}
	return out
}

// Replay runs r with limit over the series, one live tick at a time.
func (s ReplaySeries) Replay(r Rule, limit Limit) []ReplayFiring {
	state := Rule{ID: r.ID, Comparator: r.Comparator, Threshold: limit.Threshold, ForDuration: limit.ForDuration}
	streaks := newStreakTracker()
	below := r.Comparator == LessThan || r.Comparator == LessOrEqual
	var out []ReplayFiring
	read := 0
	lookback := sampleLookback()
	for now := s.From; !now.After(s.To); now = now.Add(backtestTick) {
		for read < len(s.Points) && s.Points[read].Timestamp.Unix() <= now.Unix() {
			read++
		}
		var value *float64
		if read > 0 && s.Points[read-1].Timestamp.Unix() >= now.Unix()-int64(max(lookback, s.widths[read-1])/time.Second) {
			value = &s.Points[read-1].Value
		}
		prev := state
		state = streaks.apply(prev, applyReading(prev, prev, value, now), max(r.ConsecutiveFailures, 1), now)
		switch {
		case state.Firing && !prev.Firing:
			out = append(out, ReplayFiring{At: now, Peak: *value})
		case state.Firing && below:
			out[len(out)-1].Peak = math.Min(out[len(out)-1].Peak, *value)
		case state.Firing:
			out[len(out)-1].Peak = math.Max(out[len(out)-1].Peak, *value)
		case prev.Firing:
			until := now
			out[len(out)-1].Until, out[len(out)-1].Lost = &until, value == nil
		}
	}
	return out
}

// SuggestPolicy bounds what Suggest may propose.
type SuggestPolicy struct {
	// MaxFirings is how many firings a calmer rule may still have.
	MaxFirings int
	// KeepAfter is the length from which a firing counts as a real problem that must still fire.
	KeepAfter time.Duration
	// HighestLimit is the highest limit allowed, zero when the app has no limit of its own to compare with.
	HighestLimit float64
}

// Suggestion is a calmer limit and what the replay says about it.
type Suggestion struct {
	Limit    Limit
	Now, New []ReplayFiring
}

var (
	suggestWaits   = []time.Duration{2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute}
	suggestFactors = []float64{1.1, 1.25, 1.5}
)

// Suggest looks for the smallest change that calms r. A longer wait comes first, since it keeps the limit itself.
// Every long or still running firing must fire with the new limit too, otherwise nothing is suggested.
func (s ReplaySeries) Suggest(r Rule, p SuggestPolicy) (Suggestion, bool) {
	// Hourly averages flatten the long firings this has to protect.
	if !suggestable(r) || s.Resolution > time.Minute {
		return Suggestion{}, false
	}
	now := s.Replay(r, RuleLimit(r))
	if len(now) <= p.MaxFirings {
		return Suggestion{}, false
	}
	var tries []Limit
	for _, wait := range suggestWaits {
		if wait > r.ForDuration && wait < p.KeepAfter {
			tries = append(tries, Limit{Threshold: r.Threshold, ForDuration: wait})
		}
	}
	if p.HighestLimit > 0 && r.Threshold > 0 && (r.Comparator == GreaterThan || r.Comparator == GreaterOrEqual) {
		for _, f := range suggestFactors {
			if limit := roundLimit(r.Threshold * f); limit > r.Threshold && limit <= p.HighestLimit {
				tries = append(tries, Limit{Threshold: limit, ForDuration: r.ForDuration})
			}
		}
	}
	for _, limit := range tries {
		next := s.Replay(r, limit)
		if len(next) <= p.MaxFirings && s.keepsLong(now, next, p.KeepAfter) {
			return Suggestion{Limit: limit, Now: now, New: next}, true
		}
	}
	return Suggestion{}, false
}

// suggestable keeps suggestions to load metrics. Disk, restart and request rules point at a cause, not at a limit.
func suggestable(r Rule) bool {
	return Replayable(r) && (r.Metric == "cpu_percent" || r.Metric == memoryUsageMetric)
}

func (s ReplaySeries) keepsLong(before, after []ReplayFiring, keep time.Duration) bool {
	end := func(f ReplayFiring) time.Time {
		if f.Until == nil {
			return s.To
		}
		return *f.Until
	}
	for _, old := range before {
		// An app that went silent while firing may have died of it, so that firing counts however short it was.
		if old.Until != nil && !old.Lost && old.Until.Sub(old.At) < keep {
			continue
		}
		kept := false
		for _, f := range after {
			if !f.At.After(end(old)) && !end(f).Before(old.At) {
				kept = true
				break
			}
		}
		if !kept {
			return false
		}
	}
	return true
}

// roundLimit keeps three digits, so a suggested limit reads like one a person would type.
func roundLimit(v float64) float64 {
	out, err := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 3, 64), 64)
	if err != nil {
		return v
	}
	return out
}
