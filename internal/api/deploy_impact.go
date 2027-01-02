package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/deploytimeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	impactVerdictWorse   = "worse"
	impactVerdictOK      = "ok"
	impactVerdictNoData  = "not_enough_data"
	impactReasonErrors   = "errors"
	impactReasonLatency  = "latency"
	impactReasonCPU      = "cpu"
	impactReasonMemory   = "memory"
	impactBytesPerMiB    = 1 << 20
	impactPercentOfWhole = 100
)

// deployImpactSide is one side of the comparison. A nil field was not measured.
type deployImpactSide struct {
	From         time.Time `json:"from"`
	To           time.Time `json:"to"`
	Requests     *int64    `json:"requests"`
	ErrorRate5xx *float64  `json:"error_rate_5xx"`
	P95Ms        *float64  `json:"p95_ms"`
	CPUPercent   *float64  `json:"cpu_percent"`
	MemoryBytes  *float64  `json:"memory_bytes"`
}

type deployImpactResource struct {
	DeployID string `json:"deploy_id"`
	// Verdict is worse, ok or not_enough_data.
	Verdict string `json:"verdict"`
	// Reasons holds errors, latency, cpu and memory.
	Reasons []string `json:"reasons"`
	// Complete is false while the after window is still filling.
	Complete         bool              `json:"complete"`
	WindowSeconds    int64             `json:"window_seconds"`
	Before           *deployImpactSide `json:"before"`
	After            *deployImpactSide `json:"after"`
	RollbackDeployID string            `json:"rollback_deploy_id,omitempty"`
}

type deployImpactLimits struct {
	ratioPercent   int
	minRequests    int
	minErrorPoints int
	minLatency     time.Duration
	minCPUPoints   int
	minMemoryMiB   int
}

// handleGetDeployImpact handles GET /api/v1/apps/{name}/deploys/{deployId}/impact.
// "latest" works.
func (rt *Router) handleGetDeployImpact(w http.ResponseWriter, r *http.Request) {
	// ref: 626647a6065a
	if r.PathValue("deployId") == "latest" && !rt.resolveLatestDeployID(w, r) {
		return
	}
	attempt, ok := rt.loadAppAttempt(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	s := rt.runtimeSettings
	window := s.Duration(ctx, runtimesettings.KeyDeployImpactWindow)
	out := deployImpactResource{
		DeployID: attempt.ID, Verdict: impactVerdictNoData, Reasons: []string{},
		WindowSeconds: int64(window.Seconds()),
	}
	if attempt.Status != store.DeployAttemptStatusSucceeded || attempt.FinishedAt == nil || rt.telemetry == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	cutover := rt.impactCutover(ctx, *attempt)
	now := time.Now()
	afterFrom := cutover.Add(s.Duration(ctx, runtimesettings.KeyBadReleaseSettle))
	afterTo := cutover.Add(window)
	out.Complete = !now.Before(afterTo)
	if !out.Complete {
		afterTo = now
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, attempt.ServiceName)
	if err != nil {
		rt.internalError(w, "api: deploy impact: list attempts", err, slog.String("deploy_id", attempt.ID))
		return
	}
	// A later release must not be counted against this one.
	for _, a := range attempts {
		if a.Status == store.DeployAttemptStatusSucceeded && a.StartedAt.After(attempt.StartedAt) && a.StartedAt.Before(afterTo) {
			afterTo, out.Complete = a.StartedAt, true
		}
	}
	out.RollbackDeployID = impactRollbackTarget(attempts, attempt.ID)
	out.Before = rt.impactSide(ctx, attempt.ServiceName, cutover.Add(-window), cutover)
	out.After = rt.impactSide(ctx, attempt.ServiceName, afterFrom, afterTo)
	out.Verdict, out.Reasons = judgeImpact(*out.Before, *out.After, deployImpactLimits{
		ratioPercent:   s.Int(ctx, runtimesettings.KeyDeployImpactResourceRatioPercent),
		minRequests:    s.Int(ctx, runtimesettings.KeyBadReleaseMinRequests),
		minErrorPoints: s.Int(ctx, runtimesettings.KeyBadReleaseMinErrorPointIncrease),
		minLatency:     s.Duration(ctx, runtimesettings.KeyBadReleaseMinLatencyIncrease),
		minCPUPoints:   s.Int(ctx, runtimesettings.KeyDeployImpactMinCPUPointIncrease),
		minMemoryMiB:   s.Int(ctx, runtimesettings.KeyDeployImpactMinMemoryIncreaseMiBs),
	}, s.Int(ctx, runtimesettings.KeyBadReleaseRatioPercent))
	writeJSON(w, http.StatusOK, out)
}

// impactCutover is when the new release took traffic, or when the deploy
// finished if no cutover was recorded.
func (rt *Router) impactCutover(ctx context.Context, attempt store.DeployAttempt) time.Time {
	var gate []store.DeployGateEvent
	if rt.deployGate != nil {
		events, err := rt.deployGate.ListGateEvents(ctx, attempt.ID)
		if err != nil {
			rt.logger.Warn("api: deploy impact: gate events", slog.String("deploy_id", attempt.ID), slog.String("error", err.Error()))
		}
		gate = events
	}
	if at, ok := deploytimeline.CutoverAt(gate, rt.traceRows(ctx, attempt.ID)); ok {
		return at
	}
	return *attempt.FinishedAt
}

func (rt *Router) impactSide(ctx context.Context, app string, from, to time.Time) *deployImpactSide {
	side := &deployImpactSide{From: from, To: to}
	if !to.After(from) {
		return side
	}
	if w := requestWindow(ctx, rt.telemetry, app, from, to); w.HasTraffic {
		requests := int64(w.Requests)
		side.Requests, side.ErrorRate5xx, side.P95Ms = &requests, &w.ErrorRate5xx, &w.P95Ms
	}
	side.CPUPercent = rt.impactAverage(ctx, app, metricCPU, from, to)
	side.MemoryBytes = rt.impactAverage(ctx, app, metricMemoryUsage, from, to)
	return side
}

func (rt *Router) impactAverage(ctx context.Context, app, metric string, from, to time.Time) *float64 {
	samples, err := rt.telemetry.QueryMetrics(ctx, resourceIDForApp(app), metric, from, to)
	if err != nil {
		rt.logger.Warn("api: deploy impact: metric query", slog.String("name", app), slog.String("error", err.Error()))
		return nil
	}
	var sum float64
	var n int64
	for _, s := range samples {
		if s.Count > 0 {
			sum += s.Sum
			n += int64(s.Count)
		} else {
			sum += s.Value
			n++
		}
	}
	if n == 0 {
		return nil
	}
	avg := sum / float64(n)
	return &avg
}

// judgeImpact compares only what was measured on both sides.
func judgeImpact(before, after deployImpactSide, l deployImpactLimits, latencyRatioPercent int) (string, []string) {
	reasons := []string{}
	compared := false
	if before.Requests != nil && after.Requests != nil &&
		*before.Requests >= int64(l.minRequests) && *after.Requests >= int64(l.minRequests) {
		compared = true
		if rise := (*after.ErrorRate5xx - *before.ErrorRate5xx) * impactPercentOfWhole; rise > 0 && rise >= float64(l.minErrorPoints) {
			reasons = append(reasons, impactReasonErrors)
		}
		if grew(*before.P95Ms, *after.P95Ms, float64(l.minLatency.Milliseconds()), latencyRatioPercent) {
			reasons = append(reasons, impactReasonLatency)
		}
	}
	if before.CPUPercent != nil && after.CPUPercent != nil {
		compared = true
		if grew(*before.CPUPercent, *after.CPUPercent, float64(l.minCPUPoints), l.ratioPercent) {
			reasons = append(reasons, impactReasonCPU)
		}
	}
	if before.MemoryBytes != nil && after.MemoryBytes != nil {
		compared = true
		if grew(*before.MemoryBytes, *after.MemoryBytes, float64(l.minMemoryMiB)*impactBytesPerMiB, l.ratioPercent) {
			reasons = append(reasons, impactReasonMemory)
		}
	}
	switch {
	case !compared:
		return impactVerdictNoData, reasons
	case len(reasons) > 0:
		return impactVerdictWorse, reasons
	default:
		return impactVerdictOK, reasons
	}
}

// grew says whether a value rose by both the absolute and the relative amount.
func grew(before, after, minIncrease float64, ratioPercent int) bool {
	rise := after - before
	return rise > 0 && rise >= minIncrease && after*impactPercentOfWhole >= before*float64(ratioPercent)
}

// impactRollbackTarget is the release before this one, offered only while
// this deploy is the one running.
func impactRollbackTarget(newestFirst []store.DeployAttempt, deployID string) string {
	var current *store.DeployAttempt
	for i := range newestFirst {
		a := newestFirst[i]
		if a.Status != store.DeployAttemptStatusSucceeded || a.Source == store.DeployAttemptSourceStop {
			continue
		}
		if current == nil {
			if a.ID != deployID {
				return ""
			}
			current = &a
			continue
		}
		if a.Image != current.Image || a.ImageDigest != current.ImageDigest || a.CommitSHA != current.CommitSHA {
			return a.ID
		}
	}
	return ""
}
