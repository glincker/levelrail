package api

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/prpreview"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// previewBudget is what all previews together may reserve; zero fields are off.
func (rt *Router) previewBudget(ctx context.Context) prpreview.Cost {
	// ref: 060c11435b4e
	if rt.runtimeSettings == nil {
		return prpreview.Cost{}
	}
	mib := max(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPreviewBudgetMemoryMiB), 0)
	millis := max(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPreviewBudgetCPUMillis), 0)
	return prpreview.Cost{MemoryBytes: int64(mib) << 20, NanoCPUs: int64(millis) * (nanoCPUsPerCore / 1000)}
}

// previewEstimate is what a preview of appName will reserve once its services are saved.
func (rt *Router) previewEstimate(ctx context.Context, appName string) (prpreview.Cost, error) {
	s := rt.withPreviewSizeProfile(ctx, rt.previewSettings(ctx, appName))
	services := 1
	if rt.gitSources != nil {
		gs, err := rt.gitSources.GetGitSource(ctx, appName)
		if err != nil && !errors.Is(err, store.ErrGitSourceNotFound) {
			return prpreview.Cost{}, fmt.Errorf("load git source of %q: %w", appName, err)
		}
		if gs != nil && len(gs.Services) > 0 {
			services = max(len(withoutExcludedServices(gs.Services, s.ExcludeServices)), 1)
		}
	}
	memory, cpu := previewResourceLimits(s)
	return prpreview.Cost{
		MemoryBytes: previewMemoryBytes(memory) * int64(services),
		NanoCPUs:    int64(cpu*nanoCPUsPerCore) * int64(services),
	}, nil
}

// previewReservation is what the saved services of one preview reserve.
func (rt *Router) previewReservation(ctx context.Context, previewName string) (prpreview.Cost, error) {
	services, err := rt.appGroups.ListServicesByApp(ctx, previewName)
	if err != nil {
		return prpreview.Cost{}, fmt.Errorf("list services of %q: %w", previewName, err)
	}
	if len(services) == 0 {
		svc, err := rt.apps.GetDesiredService(ctx, previewName)
		if errors.Is(err, store.ErrServiceNotFound) {
			return prpreview.Cost{}, nil
		}
		if err != nil {
			return prpreview.Cost{}, fmt.Errorf("load service %q: %w", previewName, err)
		}
		services = []store.DesiredService{*svc}
	}
	var total prpreview.Cost
	for _, s := range services {
		have := serviceReservation(s.Resources, s.Replicas)
		total = total.Add(prpreview.Cost{MemoryBytes: have.MemoryBytes, NanoCPUs: have.NanoCPUs})
	}
	return total, nil
}

// previewUsage sums what previews reserve, leaving out the ids in skip. A preview
// still deploying counts at least its estimate, so two admissions cannot share room.
func (rt *Router) previewUsage(ctx context.Context, all []store.PreviewEnvironment, skip map[string]bool) (prpreview.Cost, error) {
	var total prpreview.Cost
	for _, p := range all {
		if skip[p.ID] {
			continue
		}
		have, err := rt.previewReservation(ctx, p.PreviewAppID)
		if err != nil {
			return prpreview.Cost{}, err
		}
		if p.Status == store.PreviewStatusDeploying || (p.Status == store.PreviewStatusActive && have == (prpreview.Cost{})) {
			want, err := rt.previewEstimate(ctx, p.AppName)
			if err != nil {
				return prpreview.Cost{}, err
			}
			have = have.Max(want)
		}
		total = total.Add(have)
	}
	return total, nil
}

// previewBudgetReason is why a new preview of appName does not fit the budget, or "".
// plan holds what the count cap is about to evict; the budget itself never evicts.
func (rt *Router) previewBudgetReason(ctx context.Context, budget prpreview.Cost, all []store.PreviewEnvironment, appName, selfID string, plan []previewEviction) (string, error) {
	if budget == (prpreview.Cost{}) {
		return "", nil
	}
	skip := map[string]bool{selfID: true}
	for _, ev := range plan {
		skip[ev.victim.ID] = true
	}
	used, err := rt.previewUsage(ctx, all, skip)
	if err != nil {
		return "", err
	}
	next, err := rt.previewEstimate(ctx, appName)
	if err != nil {
		return "", err
	}
	return prpreview.OverBudget(budget, used, next), nil
}
