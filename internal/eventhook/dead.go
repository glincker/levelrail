package eventhook

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

type deadReader interface {
	DeadEventDeliveries(ctx context.Context) ([]store.DeadEventWebhook, error)
}

// Dead lists webhooks with given-up deliveries; nil when the store cannot count them.
func (s *Service) Dead(ctx context.Context) ([]store.DeadEventWebhook, error) {
	// ref: 4bbbbb56d668
	r, ok := s.d.Store.(deadReader)
	if !ok {
		return nil, nil
	}
	return r.DeadEventDeliveries(ctx)
}
