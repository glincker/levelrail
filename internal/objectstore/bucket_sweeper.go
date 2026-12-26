package objectstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
)

// BucketStore is the bucket row surface the sweeper needs.
type BucketStore interface {
	ListStorageBuckets(ctx context.Context) ([]store.StorageBucket, error)
	MarkStorageBucketSwept(ctx context.Context, id string, at time.Time) error
}

// BucketSweeper expires objects in buckets that have a lifecycle rule.
type BucketSweeper struct {
	Store    BucketStore
	Resolver *Resolver
	Logger   *slog.Logger
	Tick     time.Duration
	Now      func() time.Time
	// Lifecycle and Limits enable the per-bucket rule list; nil keeps only the single lifecycle_days rule.
	Lifecycle LifecycleStore
	Limits    func(ctx context.Context) LifecycleLimits
}

// Run sweeps every Tick (default hourly) until ctx ends. Buckets with no rule cost one list query.
func (s *BucketSweeper) Run(ctx context.Context) {
	tick := s.Tick
	if tick <= 0 {
		tick = time.Hour
	}
	loop := footprint.Track("storage bucket sweep", tick)
	defer loop.Active()()
	// A timer, not a ticker, so a changed interval setting applies after the next pass.
	t := time.NewTimer(s.nextWait(ctx, tick))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			start := time.Now()
			s.SweepAll(ctx)
			loop.Observe(start, nil)
			t.Reset(s.nextWait(ctx, tick))
		}
	}
}

func (s *BucketSweeper) nextWait(ctx context.Context, fallback time.Duration) time.Duration {
	if s.Limits != nil {
		if lim := s.Limits(ctx); lim.Interval > 0 {
			return lim.Interval
		}
	}
	return fallback
}

// SweepAll runs the lifecycle rule of every bucket that has one.
func (s *BucketSweeper) SweepAll(ctx context.Context) {
	buckets, err := s.Store.ListStorageBuckets(ctx)
	if err != nil {
		s.Logger.Error("storage buckets: list for sweep failed", slog.String("error", err.Error()))
		return
	}
	for _, b := range buckets {
		if ctx.Err() != nil {
			return
		}
		if b.LifecycleDays > 0 {
			if _, err := s.Sweep(ctx, b); err != nil {
				s.Logger.Warn("storage buckets: sweep failed", slog.String("bucket_id", b.ID), slog.String("error", err.Error()))
			}
		}
		if _, err := s.SweepRules(ctx, b); err != nil {
			s.Logger.Warn("storage buckets: rule sweep failed", slog.String("bucket_id", b.ID), slog.String("error", err.Error()))
		}
	}
}

// ErrNoLifecycleRule means the bucket has neither an age rule nor an enabled prefix rule.
var ErrNoLifecycleRule = errors.New("objectstore: bucket has no lifecycle rule")

// RunNow runs every rule of b on demand. A failed rule is returned as an error, never as success.
func (s *BucketSweeper) RunNow(ctx context.Context, b store.StorageBucket) (SweepResult, error) {
	var res SweepResult
	if b.LifecycleDays > 0 {
		age, err := s.Sweep(ctx, b)
		if err != nil {
			return age, err
		}
		res = age
	}
	outcomes, err := s.SweepRules(ctx, b)
	if err != nil {
		return res, fmt.Errorf("objectstore: %w", err)
	}
	if b.LifecycleDays <= 0 && len(outcomes) == 0 {
		return res, ErrNoLifecycleRule
	}
	var failed []error
	for _, oc := range outcomes {
		res.Deleted += oc.Deleted
		res.Bytes += oc.Bytes
		failed = append(failed, oc.Err)
	}
	return res, errors.Join(failed...)
}

// Sweep deletes objects in b older than its lifecycle days.
func (s *BucketSweeper) Sweep(ctx context.Context, b store.StorageBucket) (SweepResult, error) {
	if b.LifecycleDays <= 0 {
		return SweepResult{}, fmt.Errorf("objectstore: bucket %q has no lifecycle rule", b.ID)
	}
	client, _, err := s.Resolver.Client(ctx, b.TargetID)
	if err != nil {
		return SweepResult{}, err
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	res, err := client.SweepExpired(ctx, b.Prefix, now.AddDate(0, 0, -b.LifecycleDays))
	if err != nil {
		return res, err
	}
	if err := s.Store.MarkStorageBucketSwept(ctx, b.ID, now); err != nil {
		return res, fmt.Errorf("objectstore: %w", err)
	}
	return res, nil
}
