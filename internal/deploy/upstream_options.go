package deploy

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

// UpstreamOptionsStore persists app.yaml's upstreamProtocol and maxInFlight. *store.DB satisfies it.
type UpstreamOptionsStore interface {
	GetAppUpstreamOptions(ctx context.Context, app string) (store.AppUpstreamOptions, error)
	SetAppUpstreamOptions(ctx context.Context, o store.AppUpstreamOptions) error
}

// WithUpstreamOptionsStore makes a deploy persist those fields. A field left out keeps the saved value.
func WithUpstreamOptionsStore(s UpstreamOptionsStore) Option {
	// ref: c15129d7e9b6
	return func(p *Pipeline) { p.upstreamOptions = s }
}

func (p *Pipeline) saveUpstreamOptions(ctx context.Context, req Request) error {
	proto, limit := req.Service.UpstreamProtocol, req.Service.MaxInFlight
	if p.upstreamOptions == nil || (proto == "" && limit == 0) {
		return nil
	}
	o, err := p.upstreamOptions.GetAppUpstreamOptions(ctx, req.ServiceName)
	if err != nil {
		return fmt.Errorf("deploy: service %q: load upstream options: %w", req.ServiceName, err)
	}
	o.App = req.ServiceName
	switch proto {
	case "h2c":
		o.Protocol = proto
	case "http":
		o.Protocol = ""
	}
	if limit > 0 {
		o.MaxInFlight = limit
	}
	if err := p.upstreamOptions.SetAppUpstreamOptions(ctx, o); err != nil {
		return fmt.Errorf("deploy: service %q: save upstream options: %w", req.ServiceName, err)
	}
	return nil
}
