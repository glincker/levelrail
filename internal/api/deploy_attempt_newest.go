package api

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

// newestDeployAttempt returns name's newest attempt, or nil when there is none.
// The attempt may lack its config snapshot.
func (rt *Router) newestDeployAttempt(ctx context.Context, name string) (*store.DeployAttempt, error) {
	return rt.latestDeployAttempt(ctx, name)
}
