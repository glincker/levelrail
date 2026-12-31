package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/whlog"
)

// ErrWebhookAttemptNotFound is returned when no attempt row has the given id.
var ErrWebhookAttemptNotFound = errors.New("store: webhook attempt not found")

const webhookAttemptColumns = `id, kind, target_id, delivery_id, event, attempt, status_code, duration_ms, error, payload_sha256, payload_bytes, created_at`

// RecordWebhookAttempt stores one attempt and trims the target to its newest a.Retain rows (0 keeps all).
func (db *DB) RecordWebhookAttempt(ctx context.Context, a whlog.Attempt) error {
	// ref: 9c747884258f
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("store: webhook attempt id: %w", err)
	}
	id := "wha_" + hex.EncodeToString(b)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: record webhook attempt: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO webhook_delivery_attempts (`+webhookAttemptColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, a.Kind, a.TargetID, a.DeliveryID, a.Event, a.Attempt, a.StatusCode, a.DurationMS,
		secretmask.Mask(truncateAttemptError(a.Error)), a.PayloadSHA256, a.PayloadBytes, time.Now().UTC().Format(appEventTimeFormat)); err != nil {
		return fmt.Errorf("store: insert webhook attempt: %w", err)
	}
	if a.Retain > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM webhook_delivery_attempts WHERE target_id = ? AND id NOT IN
			(SELECT id FROM webhook_delivery_attempts WHERE target_id = ? ORDER BY created_at DESC, id DESC LIMIT ?)`, a.TargetID, a.TargetID, a.Retain); err != nil {
			return fmt.Errorf("store: trim webhook attempts: %w", err)
		}
	}
	return tx.Commit()
}

func scanWebhookAttempt(s interface{ Scan(dest ...any) error }) (whlog.Attempt, error) {
	var (
		a       whlog.Attempt
		created string
	)
	if err := s.Scan(&a.ID, &a.Kind, &a.TargetID, &a.DeliveryID, &a.Event, &a.Attempt, &a.StatusCode, &a.DurationMS,
		&a.Error, &a.PayloadSHA256, &a.PayloadBytes, &created); err != nil {
		return whlog.Attempt{}, err
	}
	a.CreatedAt, _ = parseStatusTime(created)
	return a, nil
}

// ListWebhookAttempts returns a target's newest attempts first.
func (db *DB) ListWebhookAttempts(ctx context.Context, targetID string, limit int) ([]whlog.Attempt, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+webhookAttemptColumns+` FROM webhook_delivery_attempts WHERE target_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, targetID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list webhook attempts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []whlog.Attempt
	for rows.Next() {
		a, err := scanWebhookAttempt(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan webhook attempt: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetWebhookAttempt returns one attempt row.
func (db *DB) GetWebhookAttempt(ctx context.Context, id string) (whlog.Attempt, error) {
	a, err := scanWebhookAttempt(db.QueryRowContext(ctx, `SELECT `+webhookAttemptColumns+` FROM webhook_delivery_attempts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return whlog.Attempt{}, ErrWebhookAttemptNotFound
	}
	if err != nil {
		return whlog.Attempt{}, fmt.Errorf("store: get webhook attempt: %w", err)
	}
	return a, nil
}

// RequeueBucketWebhookDelivery puts a retained bucket delivery back in the queue with a fresh attempt budget.
func (db *DB) RequeueBucketWebhookDelivery(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `UPDATE bucket_webhook_deliveries SET state = ?, attempts = 0, next_attempt_at = ?, last_status = 0, last_error = '', delivered_at = NULL WHERE id = ?`,
		WebhookPending, statusTime(time.Now()), id)
	if err != nil {
		return fmt.Errorf("store: requeue bucket webhook delivery: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrWebhookAttemptNotFound
	}
	return nil
}

func truncateAttemptError(s string) string {
	if len(s) > whlog.MaxErrorLen {
		return s[:whlog.MaxErrorLen]
	}
	return s
}
