package api

import (
	"context"
	"errors"

	"github.com/glincker/levelrail/internal/store"
)

// newestDeployAttempt returns name's newest attempt, or nil when there is none.
// The attempt may lack its config snapshot.
func (rt *Router) newestDeployAttempt(ctx context.Context, name string) (*store.DeployAttempt, error) {
	if p, ok := rt.deployAttempts.(deployAttemptPager); ok {
		a, err := p.LatestDeployAttempt(ctx, name)
		if errors.Is(err, store.ErrDeployAttemptNotFound) {
			return nil, nil
		}
		return a, err
	}
	list, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}
