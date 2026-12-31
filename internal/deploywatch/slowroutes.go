package deploywatch

import (
	"cmp"
	"slices"
)

// RouteTotals is one route's request count and summed latency in a window.
type RouteTotals struct {
	Route        string
	Requests     float64
	LatencyMSSum float64
}

// SlowRouteLimits says how much traffic and how much change counts.
type SlowRouteLimits struct {
	// MinRequests is needed in both windows before a route is compared.
	MinRequests float64
	// SlowerPercent and MinIncreaseMs must both be passed.
	SlowerPercent float64
	MinIncreaseMs float64
	Max           int
}

// SlowRoute is one route that answers slower after the deploy.
type SlowRoute struct {
	Route          string  `json:"route"`
	BeforeRequests int64   `json:"before_requests"`
	AfterRequests  int64   `json:"after_requests"`
	BeforeAvgMs    float64 `json:"before_avg_ms"`
	AfterAvgMs     float64 `json:"after_avg_ms"`
	SlowerPercent  float64 `json:"slower_percent"`
}

// SlowRouteComparison is the outcome. TooFew counts routes seen after the
// deploy that had too few requests on either side to say anything.
type SlowRouteComparison struct {
	Compared int
	TooFew   int
	Slower   []SlowRoute
}

// CompareRoutes finds the routes whose average latency rose past the limits.
func CompareRoutes(before, after []RouteTotals, lim SlowRouteLimits) SlowRouteComparison {
	// ref: 7116755026d1
	old := make(map[string]RouteTotals, len(before))
	for _, r := range before {
		old[r.Route] = r
	}
	out := SlowRouteComparison{Slower: []SlowRoute{}}
	for _, a := range after {
		b := old[a.Route]
		if a.Requests <= 0 {
			continue
		}
		if a.Requests < lim.MinRequests || b.Requests < lim.MinRequests || b.Requests <= 0 {
			out.TooFew++
			continue
		}
		out.Compared++
		bAvg, aAvg := b.LatencyMSSum/b.Requests, a.LatencyMSSum/a.Requests
		if aAvg-bAvg < lim.MinIncreaseMs || bAvg <= 0 {
			continue
		}
		pct := (aAvg - bAvg) / bAvg * 100
		if pct < lim.SlowerPercent {
			continue
		}
		out.Slower = append(out.Slower, SlowRoute{Route: a.Route, BeforeRequests: int64(b.Requests), AfterRequests: int64(a.Requests),
			BeforeAvgMs: bAvg, AfterAvgMs: aAvg, SlowerPercent: pct})
	}
	slices.SortFunc(out.Slower, func(x, y SlowRoute) int {
		return cmp.Or(cmp.Compare(y.AfterAvgMs-y.BeforeAvgMs, x.AfterAvgMs-x.BeforeAvgMs), cmp.Compare(x.Route, y.Route))
	})
	if lim.Max > 0 && len(out.Slower) > lim.Max {
		out.Slower = out.Slower[:lim.Max]
	}
	return out
}
