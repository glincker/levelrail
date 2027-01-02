package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// deployAttemptBatchMax caps how many apps one call may name; the web client chunks at the same size.
const deployAttemptBatchMax = 50

func init() {
	// ref: 18e53f4e357d
	// Every name is checked against the caller's teams, like the per app route.
	tenantRoutes["GET /api/v1/apps-deploy-attempts"] = true
}

type deployAttemptsBatchResource struct {
	Apps map[string][]deployAttemptResource `json:"apps"`
}

// handleBatchDeployAttempts handles GET /api/v1/apps-deploy-attempts?names=a,b: each named
// app's history as the per app route returns it. Unknown and unreadable names are left out.
func (rt *Router) handleBatchDeployAttempts(w http.ResponseWriter, r *http.Request) {
	var names []string
	seen := map[string]bool{}
	for _, n := range strings.Split(r.URL.Query().Get("names"), ",") {
		if n = strings.TrimSpace(n); n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	if len(names) > deployAttemptBatchMax {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("names takes at most %d apps", deployAttemptBatchMax))
		return
	}
	readable, err := rt.perAppReadDecision(r)
	if err != nil {
		rt.internalError(w, "api: batch deploy attempts: resolve caller", err)
		return
	}
	out := deployAttemptsBatchResource{Apps: map[string][]deployAttemptResource{}}
	for _, name := range names {
		ok, err := readable(name)
		if err != nil {
			rt.internalError(w, "api: batch deploy attempts: authorize", err, slog.String("name", name))
			return
		}
		if !ok {
			continue
		}
		var liveImage string
		svc, err := rt.apps.GetDesiredService(r.Context(), name)
		switch {
		case errors.Is(err, store.ErrServiceNotFound):
			// A compose stack has no service row of its own.
			if _, merr := rt.composeMembers(r.Context(), name); errors.Is(merr, store.ErrServiceNotFound) {
				continue
			} else if merr != nil {
				rt.internalError(w, "api: batch deploy attempts: load stack", merr, slog.String("name", name))
				return
			}
		case err != nil:
			rt.internalError(w, "api: batch deploy attempts: load app", err, slog.String("name", name))
			return
		default:
			liveImage = svc.Image
		}
		var attempts []deployAttemptResource
		if pager, ok := rt.deployAttempts.(deployAttemptPager); ok {
			// Newest page per app; a longer history loads through the per app route's cursor.
			attempts, _, err = rt.deployAttemptPage(r, pager, name, liveImage, deployAttemptFilter{}, "")
		} else {
			attempts, err = rt.deployAttemptHistory(r, name, liveImage)
		}
		if err != nil {
			rt.internalError(w, "api: batch deploy attempts: list", err, slog.String("name", name))
			return
		}
		out.Apps[name] = attempts
	}
	writeJSON(w, http.StatusOK, out)
}

// perAppReadDecision applies both checks of GET /apps/{name}/deploy-attempts, the resource
// gate and the handler's visibility rule, to one name at a time.
func (rt *Router) perAppReadDecision(r *http.Request) (func(name string) (bool, error), error) {
	return rt.perAppDecision(r, AbilityRead)
}

// perAppDecision is perAppReadDecision for a route gated on another read ability.
func (rt *Router) perAppDecision(r *http.Request, ability string) (func(name string) (bool, error), error) {
	principalType, principalID, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller: %w", err)
	}
	policies, err := rt.principalPolicies(r.Context(), principalType, principalID)
	if err != nil {
		return nil, fmt.Errorf("list caller policies: %w", err)
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller visibility: %w", err)
	}
	return func(name string) (bool, error) {
		allowed, hidden, err := rt.authorizeResourceInEnvironment(r.Context(), principalType, principalID, abilities, policies, ability, resourcePrefixApp+name)
		if err != nil || !allowed || hidden {
			return false, err
		}
		return rt.canReadDeploymentApp(r.Context(), canRead, name), nil
	}, nil
}
