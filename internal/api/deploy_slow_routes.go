package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/accesslog"
	"github.com/glincker/levelrail/internal/deploywatch"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// States of a slower-routes comparison.
const (
	slowStateOK          = "ok"
	slowStateTooFew      = "too_few_requests"
	slowStateWaiting     = "waiting"
	slowStateNone        = "none"
	slowStateUnavailable = "unavailable"
)

type slowRoutesResource struct {
	DeployID string `json:"deploy_id"`
	// State is ok, too_few_requests, waiting, none or unavailable.
	State       string                  `json:"state"`
	BeforeFrom  *time.Time              `json:"before_from"`
	BeforeTo    *time.Time              `json:"before_to"`
	AfterFrom   *time.Time              `json:"after_from"`
	AfterTo     *time.Time              `json:"after_to"`
	MinRequests int                     `json:"min_requests"`
	Compared    int                     `json:"compared"`
	TooFew      int                     `json:"too_few"`
	Routes      []deploywatch.SlowRoute `json:"routes"`
}

// handleGetDeploySlowRoutes handles GET /api/v1/apps/{name}/deploys/{deployId}/slow-routes:
// routes that answer slower after this deploy than before it. "latest" works.
func (rt *Router) handleGetDeploySlowRoutes(w http.ResponseWriter, r *http.Request) {
	// ref: 1d15f704aa52
	if r.PathValue("deployId") == "latest" && !rt.resolveLatestDeployID(w, r) {
		return
	}
	attempt, ok := rt.loadAppAttempt(w, r)
	if !ok {
		return
	}
	minReq := envInt("APP_DEPLOY_SLOW_ROUTES_MIN_REQUESTS", 20)
	out := slowRoutesResource{DeployID: attempt.ID, MinRequests: minReq, Routes: []deploywatch.SlowRoute{}}
	src, ok := rt.telemetry.(telemetry.BreakdownSource)
	switch {
	case !ok:
		out.State = slowStateUnavailable
	case attempt.Status == store.DeployAttemptStatusRunning:
		out.State = slowStateWaiting
	case attempt.Status != store.DeployAttemptStatusSucceeded || attempt.FinishedAt == nil:
		out.State = slowStateNone
	}
	if out.State != "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	window := envDuration("APP_DEPLOY_SLOW_ROUTES_WINDOW", time.Hour)
	// Counters are per minute, so the minutes the deploy ran in are left out.
	beforeTo := attempt.StartedAt.Truncate(time.Minute).Add(-time.Second)
	beforeFrom := beforeTo.Add(-window)
	afterFrom := attempt.FinishedAt.Truncate(time.Minute).Add(time.Minute)
	afterTo := afterFrom.Add(window)
	if now := time.Now(); afterTo.After(now) {
		afterTo = now
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(r.Context(), attempt.ServiceName)
	if err != nil {
		rt.internalError(w, "api: slow routes: list attempts", err, slog.String("deploy_id", attempt.ID))
		return
	}
	for _, a := range attempts {
		if a.StartedAt.After(attempt.StartedAt) && a.Status == store.DeployAttemptStatusSucceeded && a.StartedAt.Before(afterTo) {
			afterTo = a.StartedAt
		}
	}
	if !afterTo.After(afterFrom) {
		out.State = slowStateWaiting
		writeJSON(w, http.StatusOK, out)
		return
	}
	id := resourceIDForApp(attempt.ServiceName)
	before, err := src.QueryBreakdown(r.Context(), id, beforeFrom, beforeTo)
	if err != nil {
		rt.internalError(w, "api: slow routes: read before", err, slog.String("deploy_id", attempt.ID))
		return
	}
	after, err := src.QueryBreakdown(r.Context(), id, afterFrom, afterTo)
	if err != nil {
		rt.internalError(w, "api: slow routes: read after", err, slog.String("deploy_id", attempt.ID))
		return
	}
	res := deploywatch.CompareRoutes(routeTotals(before), routeTotals(after), deploywatch.SlowRouteLimits{
		MinRequests:   float64(minReq),
		SlowerPercent: float64(envInt("APP_DEPLOY_SLOW_ROUTES_PERCENT", 50)),
		MinIncreaseMs: float64(envInt("APP_DEPLOY_SLOW_ROUTES_MIN_MS", 100)),
		Max:           envInt("APP_DEPLOY_SLOW_ROUTES_MAX", 20),
	})
	out.BeforeFrom, out.BeforeTo, out.AfterFrom, out.AfterTo = &beforeFrom, &beforeTo, &afterFrom, &afterTo
	out.Compared, out.TooFew, out.Routes, out.State = res.Compared, res.TooFew, res.Slower, slowStateOK
	if res.Compared == 0 {
		out.State = slowStateTooFew
	}
	writeJSON(w, http.StatusOK, out)
}

// routeTotals converts breakdown rows, with any secret in a route name hidden.
// Rows that share a name once hidden are summed.
func routeTotals(b telemetry.Breakdown) []deploywatch.RouteTotals {
	out := make([]deploywatch.RouteTotals, 0, len(b.Routes))
	at := make(map[string]int, len(b.Routes))
	for _, r := range b.Routes {
		name := secretmask.Mask(accesslog.RedactSecretPath(r.Route))
		i, seen := at[name]
		if !seen {
			i = len(out)
			at[name] = i
			out = append(out, deploywatch.RouteTotals{Route: name})
		}
		out[i].Requests += r.Requests
		out[i].LatencyMSSum += r.LatencyMSSum
	}
	return out
}
