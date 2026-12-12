package deploy

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/startorder"
)

// StartAfterStore saves what a service starts after.
type StartAfterStore interface {
	SetStartAfter(ctx context.Context, app string, refs []startorder.Ref) error
}

// WithStartAfterStore makes a deploy save the spec's startAfter: list.
func WithStartAfterStore(s StartAfterStore) Option {
	// ref: c0b1792828e9
	return func(p *Pipeline) { p.startAfter = s }
}

// saveStartAfter runs before the desired state is written so a first start is
// already ordered. A nil list leaves what the API or CLI stored.
func (p *Pipeline) saveStartAfter(ctx context.Context, req Request) error {
	if p.startAfter == nil || req.Service.StartAfter == nil || req.Preview {
		return nil
	}
	refs, err := startorder.ParseAll(req.Service.StartAfter)
	if err != nil {
		return fmt.Errorf("deploy: service %q: startAfter: %w", req.ServiceName, err)
	}
	if err := p.startAfter.SetStartAfter(ctx, req.ServiceName, refs); err != nil {
		return fmt.Errorf("deploy: service %q: save startAfter: %w", req.ServiceName, err)
	}
	return nil
}
