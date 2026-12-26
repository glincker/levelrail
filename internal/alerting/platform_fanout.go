package alerting

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

// Seeded rule IDs whose thresholds follow live runtime settings instead of the stored copy.
const (
	DefaultCrashloopRuleID = defaultRulePrefix + "crashloop"
	DefaultErrorRateRuleID = defaultRulePrefix + "error-rate-5xx"
)

// DefaultThresholds are the live values behind the seeded crash loop and 5xx rules.
type DefaultThresholds struct {
	CrashloopRestarts int
	ErrorRatePercent  float64
	// MinRequests keeps one failed request on a quiet app from reading as 100 percent.
	MinRequests float64
}

// IsDefaultRule reports whether r is one of the seeded platform rules.
func IsDefaultRule(r Rule) bool {
	return r.ResourceID == DefaultRuleResource && strings.HasPrefix(r.ID, defaultRulePrefix)
}

// WorstSince returns the resource with the most restarts after since; count is 0 when none restarted.
func (t *RestartTracker) WorstSince(since time.Time) (resourceID string, count int) {
	if t == nil {
		return "", 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, stamps := range t.restarts {
		n := 0
		for _, ts := range stamps {
			if ts.After(since) {
				n++
			}
		}
		if n > count || (n == count && n > 0 && id < resourceID) {
			resourceID, count = id, n
		}
	}
	return resourceID, count
}

// loopingApps lists every app that restarted threshold times after since, worst first. An app's worker
// speaks for it only when it restarted more often than the app itself.
func (t *RestartTracker) loopingApps(since time.Time, threshold int, window time.Duration) []firingApp {
	if t == nil {
		return nil
	}
	type loop struct {
		app, process string
		count        int
	}
	worst := map[string]loop{}
	t.mu.Lock()
	for id, stamps := range t.restarts {
		if c := countAfter(stamps, since); c > 0 && c >= threshold {
			app := strings.TrimPrefix(id, "service:")
			worst[app] = loop{app: app, count: c}
		}
	}
	for key, stamps := range t.workers {
		c := countAfter(stamps, since)
		app := strings.TrimPrefix(key.resourceID, "service:")
		cur := worst[app]
		if c > 0 && c >= threshold && (c > cur.count || (c == cur.count && cur.process != "" && key.process < cur.process)) {
			worst[app] = loop{app: app, process: key.process, count: c}
		}
	}
	t.mu.Unlock()
	loops := make([]loop, 0, len(worst))
	for _, l := range worst {
		loops = append(loops, l)
	}
	slices.SortFunc(loops, func(a, b loop) int {
		if a.count != b.count {
			return b.count - a.count
		}
		if (a.process == "") != (b.process == "") {
			if a.process == "" {
				return -1
			}
			return 1
		}
		return strings.Compare(a.app, b.app)
	})
	out := make([]firingApp, 0, len(loops))
	for _, l := range loops {
		notice := fmt.Sprintf("%s restarted %d times in %s", l.app, l.count, window)
		if l.process != "" {
			notice = workerNotice(l.app, l.process, l.count, window)
		}
		out = append(out, firingApp{app: l.app, notices: []string{notice}, value: float64(l.count)})
	}
	return out
}

// EvaluateCrashloopAll is the platform-wide crash loop rule: it fires while any app restarts threshold times inside the window.
func EvaluateCrashloopAll(tracker *RestartTracker, r Rule, threshold int, now time.Time) (Rule, string) {
	if threshold > 0 {
		r.RestartCountThreshold = threshold
	}
	since := now.Add(-r.RestartWindow)
	worst, count := tracker.WorstSince(since)
	workerApp, process, workerCount := tracker.worstWorkerAnyApp(since)
	if workerCount > count {
		worst, count = workerApp, workerCount
	} else {
		process = ""
	}
	next := r
	next.LastEvaluatedAt = &now
	v := float64(count)
	next.LastValue = &v
	next.firing = tracker.loopingApps(since, r.RestartCountThreshold, r.RestartWindow)
	notice := ""
	if count >= r.RestartCountThreshold {
		next.Subject = strings.TrimPrefix(worst, "service:")
		notice = fmt.Sprintf("%s restarted %d times in %s", strings.TrimPrefix(worst, "service:"), count, r.RestartWindow)
		if process != "" {
			notice = workerNotice(next.Subject, process, count, r.RestartWindow)
		}
	}
	return advanceState(next, r, count >= r.RestartCountThreshold || tracker.holds(r, now), 0, now), notice
}

// EvaluateErrorRateAll is the platform-wide 5xx rule: it fires while any app's 5xx share over the request window meets the threshold.
func EvaluateErrorRateAll(ctx context.Context, source MetricsSource, apps []string, r Rule, th DefaultThresholds, now time.Time) (Rule, string, error) {
	if th.ErrorRatePercent > 0 {
		r.Threshold = th.ErrorRatePercent
	}
	window := requestSignalWindow()
	next := r
	next.firing = nil
	next.LastEvaluatedAt = &now
	var worstApp string
	var worst float64
	var firstErr error
	consider := func(app string, requests, rate float64) {
		if requests < th.MinRequests {
			return
		}
		pct := rate * 100
		if pct > worst {
			worst, worstApp = pct, app
		}
		if pct > 0 && pct >= r.Threshold {
			next.firing = append(next.firing, firingApp{app: app, value: pct,
				notices: []string{fmt.Sprintf("%s: %.1f%% of responses were 5xx over the last %s", app, pct, window)}})
		}
	}
	// One grouped read replaces a query per app; a source without it, or a failed batch, uses the per-app path.
	batched := false
	if bq, ok := source.(telemetry.ManyMetricsQuerier); ok && len(apps) > 0 {
		if shares, err := telemetry.QueryErrorShareBatch(ctx, bq, apps, now.Add(-window), now, window+time.Second); err == nil || len(shares) > 0 {
			batched = true
			firstErr = err
			for _, app := range apps {
				if sh, has := shares[app]; has {
					consider(app, sh.Requests, sh.ErrorRate5xx)
				}
			}
		}
	}
	if !batched {
		for _, app := range apps {
			points, err := telemetry.QueryRequests(ctx, source, app, now.Add(-window), now, window+time.Second)
			if err != nil && len(points) == 0 {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if len(points) == 0 {
				continue
			}
			consider(app, points[0].Requests, points[0].ErrorRate5xx)
		}
	}
	slices.SortStableFunc(next.firing, func(a, b firingApp) int { return cmp.Compare(b.value, a.value) })
	v := worst
	next.LastValue = &v
	notice := ""
	hit := worstApp != "" && worst >= r.Threshold
	if hit {
		notice = fmt.Sprintf("%s: %.1f%% of responses were 5xx over the last %s", worstApp, worst, window)
	}
	return advanceState(next, r, hit, r.ForDuration, now), notice, firstErr
}
