package api

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/placement"
)

// Configured features that only the decision engine acts on.
const (
	warnZonesNeedEngine      = "zone labels are set, but spreading across zones needs the decision engine"
	warnPreferNeedEngine     = "preferred placement rules are set, but preferences need the decision engine"
	warnPrioritiesNeedEngine = "evacuation priorities are set, but they need the decision engine"
)

func engineActiveNow() bool {
	// ref: 8e8b75584112
	p := coreStatusSource.Load()
	if p == nil {
		return false
	}
	_, st := (*p)()
	return st.State == core.StateReady
}

// EngineFeatureWarnings names configured features that are ignored while no engine is active.
// A read that fails only drops its own warning.
func (rt *Router) EngineFeatureWarnings(ctx context.Context) []string {
	if engineActiveNow() {
		return nil
	}
	var zones, prefer, priority bool
	if rt.multiNode != nil {
		if cands, err := rt.placementCandidates(ctx); err == nil {
			for _, c := range cands {
				zones = zones || placement.ZoneOf(c.Labels) != ""
				prefer = prefer || slices.ContainsFunc(c.Taints, func(t placement.Taint) bool { return t.Effect == placement.EffectPreferNoSchedule })
			}
		}
	}
	if rt.apps != nil {
		if services, err := rt.apps.ListDesiredServices(ctx); err == nil {
			for _, svc := range services {
				var a placement.Affinity
				if len(svc.Affinity) > 0 && json.Unmarshal(svc.Affinity, &a) == nil {
					prefer = prefer || a.Preferred()
				}
				priority = priority || evacPriority(svc.Labels) != 0
			}
		}
	}
	var out []string
	if zones {
		out = append(out, warnZonesNeedEngine)
	}
	if prefer {
		out = append(out, warnPreferNeedEngine)
	}
	if priority {
		out = append(out, warnPrioritiesNeedEngine)
	}
	return out
}
