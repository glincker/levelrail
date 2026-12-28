package api

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

// serviceFeedHeads lists every app with only name, placement, log drain and database name when the store can.
func (rt *Router) serviceFeedHeads(ctx context.Context) ([]store.DesiredService, error) {
	// ref: bef6d56d79bb
	if hs, ok := rt.apps.(interface {
		ListServiceFeedHeads(context.Context) ([]store.DesiredService, error)
	}); ok {
		return hs.ListServiceFeedHeads(ctx)
	}
	return rt.apps.ListDesiredServices(ctx)
}
