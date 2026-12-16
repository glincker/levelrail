package api

import (
	"context"
	"fmt"
	"github.com/glincker/levelrail/internal/store"
	"net/http"
)

// hubqAccess answers per-app visibility for one request, caching each app's answer.
type hubqAccess struct {
	canSee    func(app string) bool
	canCancel func(app string) bool
	project   func(app string) string
	// serviceProject is the project of a service by exact name, with no stack fallback.
	serviceProject func(name string) string
}

func (rt *Router) hubQueueAccess(r *http.Request) (hubqAccess, error) {
	// ref: f0922edc52e8
	ctx := r.Context()
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		return hubqAccess{}, fmt.Errorf("api: hub queue visibility: %w", err)
	}
	canDeploy, _, err := rt.callerAppAccess(r, AbilityDeploy)
	if err != nil {
		return hubqAccess{}, fmt.Errorf("api: hub queue deploy access: %w", err)
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return hubqAccess{}, fmt.Errorf("api: hub queue list apps: %w", err)
	}
	projects := make(map[string]string, len(svcs))
	own := make(map[string]string, len(svcs))
	for _, s := range svcs {
		projects[s.Name], own[s.Name] = s.ProjectID, s.ProjectID
		if s.AppID != "" && projects[s.AppID] == "" {
			projects[s.AppID] = s.ProjectID
		}
	}
	_, agentLimited := rt.restrictedAgent(r)
	see := memoApp(func(app string) bool {
		// Project and instance runs are read through their own scoped routes.
		if store.IsReservedPipelineOwner(app) {
			return false
		}
		if filtered && !rt.canReadDeploymentApp(ctx, canRead, app) {
			return false
		}
		return !agentLimited || rt.agentMaySeeApp(ctx, app)
	})
	return hubqAccess{
		canSee:    see,
		canCancel: memoApp(func(app string) bool { return see(app) && canDeploy(app) }),
		project:   func(app string) string { return projects[app] },

		serviceProject: func(name string) string { return own[name] },
	}, nil
}

// agentMaySeeApp hides production apps from an agent without production reach; a lookup error hides the app.
func (rt *Router) agentMaySeeApp(ctx context.Context, app string) bool {
	kind, err := rt.agentEnvironmentKind(ctx, "app", app)
	return err == nil && kind != agentProductionEnvKind
}

func memoApp(fn func(string) bool) func(string) bool {
	seen := map[string]bool{}
	return func(app string) bool {
		v, ok := seen[app]
		if !ok {
			v = fn(app)
			seen[app] = v
		}
		return v
	}
}
