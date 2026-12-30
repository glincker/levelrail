package api

import (
	"fmt"
	"net/http"
	"net/url"
)

// scheduleRun is the existing endpoint that runs a schedule now, and the ability that route asks for.
type scheduleRun struct {
	ability, resource, path string
}

func databaseScheduleRun(name, route string) scheduleRun {
	// ref: 3f2f7c9da8ea
	// Same ability as PUT backup-schedule.
	return scheduleRun{AbilityWriteSensitive, "database:" + name, "/api/v1/databases/" + url.PathEscape(name) + route}
}

func appScheduleRun(ability, app, route string) scheduleRun {
	return scheduleRun{ability, "app:" + app, "/api/v1/apps/" + url.PathEscape(app) + route}
}

// offerScheduleRuns sets RunPath on the entries whose run route would admit the caller.
func (rt *Router) offerScheduleRuns(r *http.Request, items []scheduleEntry) error {
	principalType, principalID, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return fmt.Errorf("resolve caller: %w", err)
	}
	policies, err := rt.principalPolicies(r.Context(), principalType, principalID)
	if err != nil {
		return fmt.Errorf("list policies: %w", err)
	}
	allowed := map[string]bool{}
	for i := range items {
		run := items[i].run
		if run.path == "" {
			continue
		}
		key := run.ability + " " + run.resource
		may, seen := allowed[key]
		if !seen {
			ok, hidden, err := rt.authorizeResourceInEnvironment(r.Context(), principalType, principalID, abilities, policies, run.ability, run.resource)
			if err != nil {
				return fmt.Errorf("authorize run: %w", err)
			}
			may = ok && !hidden
			allowed[key] = may
		}
		if may {
			items[i].RunPath = run.path
		}
	}
	return nil
}
