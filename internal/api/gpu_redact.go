package api

import (
	"context"
	"strings"

	"github.com/glincker/levelrail/internal/models"
)

const hiddenGPUHolder = "another app"

// redactHolders renames the claims of holders the caller cannot read, so a refusal does not name them.
// visible may be nil, which hides every app. Models belong to the instance.
func (p *gpuPlanner) redactHolders(ctx context.Context, visible func(portHolder) bool) {
	scope, gated := callerTeamScope(ctx)
	instance := gated && (scope == nil || scope.instance)
	appPrefix := models.ServiceClaimName("")
	for node, claims := range p.claims {
		for i, c := range claims {
			name, isApp := strings.CutPrefix(c.Name, appPrefix)
			switch {
			case isApp && visible != nil && visible(portHolder{Kind: holderKindApp, Holder: name}):
			case !isApp && instance:
			default:
				p.claims[node][i].Name = hiddenGPUHolder
			}
		}
	}
}
