package api

import (
	"context"
	"errors"

	"github.com/glincker/levelrail/internal/store"
)

// deployAttemptWalkPage is the page size of walkDeployAttempts; it changes cost, never results.
const deployAttemptWalkPage = 20

type attemptPageStore interface {
	ListDeployAttemptsPage(ctx context.Context, serviceName string, after *store.DeployAttemptKey, limit int) ([]store.DeployAttempt, error)
}

// latestAttempt reads only the newest attempt, without its snapshot; ok is false when there is none.
func (rt *Router) latestAttempt(ctx context.Context, name string) (store.DeployAttempt, bool, error) {
	if p, ok := rt.deployAttempts.(deployAttemptPager); ok {
		a, err := p.LatestDeployAttempt(ctx, name)
		if errors.Is(err, store.ErrDeployAttemptNotFound) {
			return store.DeployAttempt{}, false, nil
		}
		if err != nil {
			return store.DeployAttempt{}, false, err
		}
		return *a, true, nil
	}
	all, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil || len(all) == 0 {
		return store.DeployAttempt{}, false, err
	}
	return all[0], true, nil
}

// walkDeployAttempts visits an app's attempts newest first until visit returns true, reading a
// page at a time so a caller that needs the recent ones never loads the whole history. No snapshots.
func (rt *Router) walkDeployAttempts(ctx context.Context, name string, visit func(store.DeployAttempt) bool) error {
	// ref: 0ef0e3ccccdc
	pager, ok := rt.deployAttempts.(attemptPageStore)
	if !ok {
		all, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
		for _, a := range all {
			if visit(a) {
				break
			}
		}
		return err
	}
	var after *store.DeployAttemptKey
	for {
		page, err := pager.ListDeployAttemptsPage(ctx, name, after, deployAttemptWalkPage)
		if err != nil {
			return err
		}
		for _, a := range page {
			if visit(a) {
				return nil
			}
		}
		if len(page) < deployAttemptWalkPage {
			return nil
		}
		key := store.KeyOf(page[len(page)-1])
		after = &key
	}
}
