package deploy

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// PublishLocks is the store surface the pipeline needs to hold a build back
// from going live while its app is locked.
type PublishLocks interface {
	GetPublishLock(ctx context.Context, name string) (*store.PublishLock, error)
	SaveHeldBuild(ctx context.Context, deployID string, svc store.DesiredService, at time.Time) error
}

// heldBaseStore is implemented by lock stores that keep a held build's base row.
type heldBaseStore interface {
	SetHeldBuildBase(ctx context.Context, deployID string, base store.DesiredService) error
}

// WithPublishLocks makes builds of a locked app finish without becoming
// live: the would-be desired state is saved as a held build instead.
func WithPublishLocks(l PublishLocks) Option {
	return func(p *Pipeline) { p.locks = l }
}

// publishLocked reads the app's publish lock from the store, never a cache.
func (p *Pipeline) publishLocked(ctx context.Context, req Request) (bool, error) {
	if p.locks == nil {
		return false, nil
	}
	lock, err := p.locks.GetPublishLock(ctx, req.ServiceName)
	if err != nil {
		return false, fmt.Errorf("check publish lock: %w", err)
	}
	return lock != nil, nil
}

// holdForLock saves desired as a held build and reports true when the app is locked. A build that
// was locked when its snapshot was skipped stays held; a lock set during the snapshot holds it too.
func (p *Pipeline) holdForLock(ctx context.Context, req Request, desired store.DesiredService, locked bool) (bool, error) {
	if !locked {
		var err error
		if locked, err = p.publishLocked(ctx, req); err != nil || !locked {
			return false, err
		}
	}
	id := req.AttemptID
	if id == "" {
		var err error
		if id, err = store.NewDeployAttemptID(); err != nil {
			return false, fmt.Errorf("mint held build id: %w", err)
		}
	}
	if err := p.locks.SaveHeldBuild(ctx, id, desired, time.Now()); err != nil {
		return false, fmt.Errorf("save held build: %w", err)
	}
	if s, ok := p.locks.(heldBaseStore); ok && req.baseline != nil {
		if err := s.SetHeldBuildBase(ctx, id, *req.baseline); err != nil {
			return false, fmt.Errorf("save held build base: %w", err)
		}
	}
	p.logger.Info("deploy: build held by publish lock", slog.String("service", req.ServiceName), slog.String("deploy_id", id))
	return true, nil
}
