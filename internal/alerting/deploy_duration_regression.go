package alerting

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// KindDeployDurationRegression is platform-wide: it fires while an app's build or deploy p50 is
// well above its own earlier p50. Each notice line names the stage that grew.
const KindDeployDurationRegression Kind = "deploy_duration_regression"

// Stages a DurationSeries can describe.
const (
	DurationStageBuild  = "build"
	DurationStageDeploy = "deploy"
)

// DurationSeries holds one app's succeeded run durations in seconds for one stage, newest first.
type DurationSeries struct {
	App     string
	Stage   string
	Seconds []int64
	// BudgetSeconds, set on the deploy stage only, is the app's time budget; 0 is none.
	BudgetSeconds int64
	// LatestSeconds is the newest deploy's whole time, waits included, and
	// LargestWait names what it waited on longest.
	LatestSeconds      int64
	LargestWait        string
	LargestWaitSeconds int64
}

// DurationSource lists the recent succeeded build and deploy durations per app.
type DurationSource interface {
	RecentDurations(ctx context.Context) ([]DurationSeries, error)
}

// DurationRegressionPolicy is the live setting trio: Percent 0 turns the check off, Recent is how
// many newest runs form the current p50 and Baseline how many runs before them form the baseline p50.
type DurationRegressionPolicy struct {
	Percent  int
	Recent   int
	Baseline int
}

// EvaluateDeployDurationRegression runs one KindDeployDurationRegression rule. A series needs
// Recent+Baseline runs before it is judged, so a young app never fires.
func EvaluateDeployDurationRegression(ctx context.Context, source DurationSource, policy DurationRegressionPolicy, r Rule, now time.Time) (Rule, string, error) {
	next := r
	next.LastEvaluatedAt = &now
	regression := policy.Percent > 0 && policy.Recent > 0 && policy.Baseline > 0
	series, err := source.RecentDurations(ctx)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: read durations: %w", r.ID, err)
	}
	var bad, over []string
	for _, s := range series {
		if line := overBudget(s); line != "" {
			over = append(over, line)
		}
		if !regression || len(s.Seconds) < policy.Recent+policy.Baseline {
			continue
		}
		cur := medianInt64(s.Seconds[:policy.Recent])
		base := medianInt64(s.Seconds[policy.Recent : policy.Recent+policy.Baseline])
		if base <= 0 || cur*100 <= base*int64(100+policy.Percent) {
			continue
		}
		bad = append(bad, fmt.Sprintf("%s %s: p50 is %ds, up %d%% from a usual %ds", s.App, s.Stage, cur, (cur-base)*100/base, base))
	}
	// The per app budget works even when the regression check is off.
	if !regression && len(over) == 0 {
		next.PendingSince, next.Firing, next.FiringSince = nil, false, nil
		return next, "", nil
	}
	v := float64(len(bad) + len(over))
	next.LastValue = &v
	var parts []string
	if len(bad) > 0 {
		parts = append(parts, "deploy duration regression: "+strings.Join(bad, "; "))
	}
	if len(over) > 0 {
		parts = append(parts, "over deploy time budget: "+strings.Join(over, "; "))
	}
	return advanceState(next, r, v > 0, 0, now), strings.Join(parts, ". "), nil
}

func overBudget(s DurationSeries) string {
	if s.BudgetSeconds <= 0 || s.LatestSeconds <= s.BudgetSeconds {
		return ""
	}
	line := fmt.Sprintf("%s: %ds against a budget of %ds", s.App, s.LatestSeconds, s.BudgetSeconds)
	if s.LargestWait != "" {
		line += fmt.Sprintf(", largest wait %s %ds", s.LargestWait, s.LargestWaitSeconds)
	}
	return line
}
