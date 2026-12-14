package alerting

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/costbudget"
)

// CostAnomalySource lists the apps whose daily cost jumped over their trailing baseline today.
type CostAnomalySource interface {
	CostAnomalies(ctx context.Context) ([]costbudget.Anomaly, error)
}

// EvaluateCostAnomaly runs one KindCostAnomaly rule. It returns the notice and one key per
// app and day, so a rule that stays firing announces only newly flagged apps.
func EvaluateCostAnomaly(ctx context.Context, src CostAnomalySource, r Rule, now time.Time) (Rule, string, []string, error) {
	// ref: 130b7a7053ef
	found, err := src.CostAnomalies(ctx)
	if err != nil {
		return r, "", nil, fmt.Errorf("alerting: evaluate rule %q: cost anomalies: %w", r.ID, err)
	}
	next := r
	next.LastEvaluatedAt = &now
	v := float64(len(found))
	next.LastValue = &v
	var parts, keys []string
	for _, a := range found {
		keys = append(keys, a.Key+"@"+a.Day)
		parts = append(parts, fmt.Sprintf("%s cost %.2f on %s is %.1fx its usual %.2f (top driver %s, +%.2f)", a.Key, a.Today, a.Day, a.Ratio, a.Baseline, a.Driver, a.DriverDelta))
	}
	notice := ""
	if len(parts) > 0 {
		notice = "cost anomaly: " + strings.Join(parts, "; ")
	}
	return advanceState(next, r, len(found) > 0, 0, now), notice, keys, nil
}
