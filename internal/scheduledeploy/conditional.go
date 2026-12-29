package scheduledeploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ticker"
)

// ConditionalStore is the store surface the condition watcher needs.
type ConditionalStore interface {
	ListPendingConditionalPromotions(ctx context.Context) ([]store.ConditionalPromotion, error)
	ClaimScheduledDeploy(ctx context.Context, id string, seen, at time.Time) error
	FinishScheduledDeploy(ctx context.Context, id, status, reason, approvalID string, at time.Time) error
}

// ConditionCheck returns why a waiting promotion may no longer run, or "" while it may.
type ConditionCheck interface {
	CheckPromotionCondition(ctx context.Context, c store.ConditionalPromotion) (string, error)
}

// ConditionalWatcher ends a scheduled promotion as soon as its source stops qualifying,
// instead of finding out at run time.
type ConditionalWatcher struct {
	Store  ConditionalStore
	Check  ConditionCheck
	Notify Notifier
	Logger *slog.Logger
	Now    func() time.Time
}

// Tick checks every waiting conditional promotion once.
func (w *ConditionalWatcher) Tick(ctx context.Context) error {
	// ref: cf4fb1848cb3
	now := time.Now
	if w.Now != nil {
		now = w.Now
	}
	list, err := w.Store.ListPendingConditionalPromotions(ctx)
	if err != nil {
		return fmt.Errorf("scheduledeploy: list conditional: %w", err)
	}
	var errs []error
	for _, c := range list {
		why, err := w.Check.CheckPromotionCondition(ctx, c)
		if err != nil {
			errs = append(errs, fmt.Errorf("conditional promotion %s: %w", c.Deploy.ID, err))
			continue
		}
		if why == "" {
			continue
		}
		at := now()
		// Claiming first keeps the one-shot runner from firing it while it is being ended.
		if err := w.Store.ClaimScheduledDeploy(ctx, c.Deploy.ID, c.Deploy.UpdatedAt, at); err != nil {
			if !errors.Is(err, store.ErrScheduledDeployNotPending) {
				errs = append(errs, err)
			}
			continue
		}
		reason := "condition failed: " + why
		if err := w.Store.FinishScheduledDeploy(ctx, c.Deploy.ID, store.ScheduledDeployFailed, reason, "", at); err != nil {
			errs = append(errs, err)
			continue
		}
		if w.Notify != nil {
			w.Notify.NotifyScheduledDeploy(ctx, c.Deploy, store.ScheduledDeployFailed, reason)
		}
	}
	return errors.Join(errs...)
}

// Run ticks on interval until ctx is done.
func (w *ConditionalWatcher) Run(ctx context.Context, interval time.Duration) error {
	t := time.NewTicker(ticker.Safe(interval, ticker.DefaultInterval))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			if err := w.Tick(ctx); err != nil && w.Logger != nil {
				w.Logger.Warn("scheduledeploy: conditional tick had errors", slog.String("error", err.Error()))
			}
		}
	}
}
