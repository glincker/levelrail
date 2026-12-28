package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ConditionalPromotion is a pending scheduled promotion with health conditions.
type ConditionalPromotion struct {
	Deploy         ScheduledDeploy
	HealthySeconds int64
}

// SaveConditionalPromotion attaches conditions to a scheduled promotion.
func (db *DB) SaveConditionalPromotion(ctx context.Context, id string, healthy time.Duration, at time.Time) error {
	// ref: 140f3238367e
	if _, err := db.ExecContext(ctx, `INSERT INTO conditional_promotions (scheduled_deploy_id, healthy_seconds, created_at) VALUES (?,?,?)`,
		id, int64(healthy/time.Second), tsString(at)); err != nil {
		return fmt.Errorf("store: save conditional promotion: %w", err)
	}
	return nil
}

// GetConditionalPromotionHealthy returns the required healthy time; ok is false when id has no condition.
func (db *DB) GetConditionalPromotionHealthy(ctx context.Context, id string) (healthy time.Duration, ok bool, err error) {
	var secs int64
	err = db.QueryRowContext(ctx, `SELECT healthy_seconds FROM conditional_promotions WHERE scheduled_deploy_id = ?`, id).Scan(&secs)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("store: get conditional promotion: %w", err)
	}
	return time.Duration(secs) * time.Second, true, nil
}

// ListPendingConditionalPromotions returns the ones still waiting to run.
func (db *DB) ListPendingConditionalPromotions(ctx context.Context) ([]ConditionalPromotion, error) {
	pending, err := db.ListScheduledDeploys(ctx, "", []string{ScheduledDeployPending}, 0)
	if err != nil {
		return nil, err
	}
	var out []ConditionalPromotion
	for _, d := range pending {
		if d.Kind != ScheduledDeployKindPromote {
			continue
		}
		healthy, ok, err := db.GetConditionalPromotionHealthy(ctx, d.ID)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, ConditionalPromotion{Deploy: d, HealthySeconds: int64(healthy / time.Second)})
		}
	}
	return out, nil
}
