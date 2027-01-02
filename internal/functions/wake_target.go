package functions

import (
	"context"
	"errors"

	"github.com/glincker/levelrail/internal/store"
)

// PrepareTarget wakes an app if needed and returns its own base URL, for other senders.
func (q *Queue) PrepareTarget(ctx context.Context, svc *store.DesiredService) (string, error) {
	// ref: 2862c12f8e9f
	if q.Target == nil {
		return "", errors.New("functions: no app target is configured")
	}
	return q.Target.Prepare(ctx, svc)
}
