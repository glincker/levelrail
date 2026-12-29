package ingress

import (
	"context"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// wellKnownLister is optional on ServiceStore: without it no domain files are served.
type wellKnownLister interface {
	ListAllWellKnownFiles(ctx context.Context) ([]store.WellKnownFile, error)
}

func (c *Controller) wellKnownFiles(ctx context.Context) ([]ingress.WellKnownFile, error) {
	// ref: 7f5ef89fb953
	l, ok := c.store.(wellKnownLister)
	if !ok {
		return nil, nil
	}
	rows, err := l.ListAllWellKnownFiles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ingress.WellKnownFile, 0, len(rows))
	for _, r := range rows {
		out = append(out, ingress.WellKnownFile{App: r.App, Host: r.Domain, Kind: r.Kind, Content: r.Content})
	}
	return out, nil
}
