package alerting

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

const memoryUsageMetric = "memory_usage_bytes"

// thresholdLookback is the floor on how old the newest sample may be before a rule counts as having no data.
const thresholdLookback = 60 * time.Second

var sampleLookbackSource atomic.Pointer[func() time.Duration]

// SetSampleLookbackSource widens the lookback to fn, since idle collection samples slower than the floor.
func SetSampleLookbackSource(fn func() time.Duration) { sampleLookbackSource.Store(&fn) }

func sampleLookback() time.Duration {
	if fn := sampleLookbackSource.Load(); fn != nil {
		return max(thresholdLookback, (*fn)())
	}
	return thresholdLookback
}

// MetricsSource is the narrow surface a threshold evaluation needs.
// *telemetry.Federator satisfies this structurally; a hand-written fake
// in tests avoids needing a real store for pure evaluation-logic tests.
type MetricsSource interface {
	QueryMetrics(ctx context.Context, resourceID, metric string, from, to time.Time) ([]telemetry.Sample, error)
}

// EvaluateThreshold returns the rule's updated state and never writes to the database itself.
// The condition must hold for ForDuration before firing, but one good sample resolves it at once, on purpose: a false resolve is less harmful than a false page.
func EvaluateThreshold(ctx context.Context, source MetricsSource, r Rule, now time.Time) (Rule, error) {
	// The short lookback finds only the latest sample; ForDuration is tracked across ticks via PendingSince, not by scanning its range.
	lookback := sampleLookback()

	var samples []telemetry.Sample
	var replica *int
	if IsRequestSignal(r.Metric) {
		v, ok, err := requestSignalValue(ctx, source, r, now)
		if err != nil {
			return r, fmt.Errorf("alerting: evaluate rule %q: request signal: %w", r.ID, err)
		}
		if ok {
			samples = []telemetry.Sample{{ResourceID: r.ResourceID, Metric: r.Metric, Timestamp: now, Value: v}}
		}
	} else if r.Metric == memoryUsageMetric {
		// The stored series is the replica average, which hides one replica near its limit.
		worst, err := telemetry.QueryWorstReplica(ctx, source, r.ResourceID, r.Metric, telemetry.MaxReplicaSeries, now.Add(-lookback), now)
		if err != nil {
			return r, fmt.Errorf("alerting: evaluate rule %q: query metrics: %w", r.ID, err)
		}
		samples, replica = worst.Samples, worst.Latest
	} else {
		var err error
		samples, err = source.QueryMetrics(ctx, r.ResourceID, r.Metric, now.Add(-lookback), now)
		if err != nil {
			return r, fmt.Errorf("alerting: evaluate rule %q: query metrics: %w", r.ID, err)
		}
	}

	next := r
	next.LastEvaluatedAt = &now
	next.WorstReplica = replica

	if len(samples) == 0 {
		return applyReading(next, r, nil, now), nil
	}
	return applyReading(next, r, &samples[len(samples)-1].Value, now), nil
}

// applyReading moves a threshold rule by one tick. The live engine and the backtest share it, so both give the same answer.
func applyReading(next, prev Rule, value *float64, now time.Time) Rule {
	if value == nil {
		// No recent data counts as not satisfied, so a silent service does not keep a firing alert alive. LastValue is kept so the last reading stays visible.
		next.PendingSince = nil
		next.Firing = false
		next.FiringSince = nil
		return next
	}
	next.LastValue = value
	return advanceState(next, prev, satisfies(*value, prev.Comparator, prev.Threshold), prev.ForDuration, now)
}

// advanceState is the pending/firing state machine shared by EvaluateThreshold and EvaluateCrashloop.
// Callers set LastEvaluatedAt and LastValue before calling it.
func advanceState(next, prev Rule, satisfied bool, forDuration time.Duration, now time.Time) Rule {
	if !satisfied {
		next.PendingSince = nil
		next.Firing = false
		next.FiringSince = nil
		return next
	}

	switch {
	case prev.Firing:
		next.PendingSince = prev.PendingSince
		next.Firing = true
		next.FiringSince = prev.FiringSince
	case prev.PendingSince != nil:
		if now.Sub(*prev.PendingSince) >= forDuration {
			next.Firing = true
			since := *prev.PendingSince
			next.FiringSince = &since
		} else {
			next.PendingSince = prev.PendingSince
		}
	default:
		if forDuration <= 0 {
			next.Firing = true
			next.FiringSince = &now
		} else {
			next.PendingSince = &now
		}
	}

	return next
}

func satisfies(value float64, c Comparator, threshold float64) bool {
	switch c {
	case GreaterThan:
		return value > threshold
	case LessThan:
		return value < threshold
	case GreaterOrEqual:
		return value >= threshold
	case LessOrEqual:
		return value <= threshold
	default:
		slog.Default().Warn("alerting: unknown comparator, treating as never-satisfied", slog.String("comparator", string(c)))
		return false
	}
}
