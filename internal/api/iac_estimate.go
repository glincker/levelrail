package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/costestimate"
	"github.com/glincker/levelrail/internal/iac"
)

// iacPlanEstimate prices a plan and checks capacity; any failure only drops detail.
func (rt *Router) iacPlanEstimate(r *http.Request, st *iac.State, res []*iac.Resource, plan iac.Plan) (out *iac.PlanEstimate) {
	// ref: 8a2fac3c5801
	defer func() {
		if p := recover(); p != nil {
			rt.logger.Warn("api: iac plan estimate failed", slog.Any("panic", p))
			out = nil
		}
	}()
	f := iac.PlanFootprint(st, res, plan)
	if len(f.Apps) == 0 && len(f.Unsized) == 0 {
		return nil
	}
	ctx := r.Context()
	in := iac.EstimateInput{Policy: rt.currentPlacementPolicy(ctx), NodeDetails: rt.callerHasAbility(r, AbilityRoot), HomeNode: map[string]string{}}
	cands, err := rt.placementCandidates(ctx)
	if err == nil && !in.NodeDetails {
		cands, err = rt.allowedPlacementCandidates(r, cands)
	}
	if err != nil {
		rt.logger.Warn("api: iac plan estimate: read nodes failed", slog.String("error", err.Error()))
		cands = nil
	}
	in.Nodes = cands
	priceIacEstimate(&in, costestimate.RateTableFromEnv())
	for _, a := range f.Apps {
		if a.Before.Replicas == 0 {
			continue
		}
		svc, err := rt.apps.GetDesiredService(ctx, a.App)
		if err != nil {
			continue
		}
		in.HomeNode[a.App] = svc.NodeID
		if svc.NodeID == "" {
			in.HomeNode[a.App] = rt.localNodeID
		}
	}
	e := iac.EstimatePlan(f, in)
	return &e
}

func priceIacEstimate(in *iac.EstimateInput, table costestimate.RateTable) {
	for _, p := range table.Providers {
		in.Providers = append(in.Providers, iac.ProviderDelta{Key: p.Key, Label: p.Label})
	}
	in.Price = func(app string, nanoCPUs, memoryBytes int64) []float64 {
		res := costestimate.Estimate(costestimate.Input{ServiceName: app, DeclaredNanoCPUs: nanoCPUs, DeclaredMemoryBytes: memoryBytes}, table)
		out := make([]float64, len(res.Providers))
		for i, p := range res.Providers {
			out[i] = p.TotalUSD
		}
		return out
	}
}
