package ingress

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

// AppUpstreamOptionsLister is optional on ServiceStore: without it every app is reached over HTTP/1.1 with no cap.
type AppUpstreamOptionsLister interface {
	ListAppUpstreamOptions(ctx context.Context) ([]store.AppUpstreamOptions, error)
}

func (c *Controller) appUpstreamOptions(ctx context.Context) (map[string]store.AppUpstreamOptions, error) {
	// ref: e405e2e375bb
	l, ok := c.store.(AppUpstreamOptionsLister)
	if !ok {
		return nil, nil
	}
	rows, err := l.ListAppUpstreamOptions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app upstream options: %w", err)
	}
	out := make(map[string]store.AppUpstreamOptions, len(rows))
	for _, r := range rows {
		out[r.App] = r
	}
	return out, nil
}
