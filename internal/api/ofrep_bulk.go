package api

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

type allFeatureFlagsLister interface {
	ListFeatureFlags(ctx context.Context) ([]store.FeatureFlag, error)
}

// featureFlagsByApp returns a lookup of one app's flags. With a bulk capable store it reads every flag once.
func (rt *Router) featureFlagsByApp(ctx context.Context) (func(app string) ([]store.FeatureFlag, error), error) {
	all, ok := rt.featureFlags.(allFeatureFlagsLister)
	if !ok {
		return func(app string) ([]store.FeatureFlag, error) {
			return rt.featureFlags.ListFeatureFlagsForService(ctx, app)
		}, nil
	}
	flags, err := all.ListFeatureFlags(ctx)
	if err != nil {
		return nil, err
	}
	byApp := map[string][]store.FeatureFlag{}
	for _, f := range flags {
		byApp[f.ServiceName] = append(byApp[f.ServiceName], f)
	}
	return func(app string) ([]store.FeatureFlag, error) { return byApp[app], nil }, nil
}
