package api

import (
	"context"

	"github.com/glincker/levelrail/internal/alerting"
)

type allDeployTargetsLister interface {
	ListAllDeployTargets(ctx context.Context) ([]alerting.DeployTarget, error)
}

// deployTargetsByResource returns a lookup of one resource's targets. With a bulk capable store it reads every target once.
func (rt *Router) deployTargetsByResource(ctx context.Context) (func(id string) ([]alerting.DeployTarget, error), error) {
	all, ok := rt.deployNotifyTargets.(allDeployTargetsLister)
	if !ok {
		return func(id string) ([]alerting.DeployTarget, error) {
			return rt.deployNotifyTargets.ListDeployTargetsForResource(ctx, id)
		}, nil
	}
	targets, err := all.ListAllDeployTargets(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string][]alerting.DeployTarget{}
	for _, t := range targets {
		byID[t.ResourceID] = append(byID[t.ResourceID], t)
	}
	return func(id string) ([]alerting.DeployTarget, error) { return byID[id], nil }, nil
}
