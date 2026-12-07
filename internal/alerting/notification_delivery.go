package alerting

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// NotificationDelivery is one recorded send attempt through a NotificationChannel, real or test.
type NotificationDelivery struct {
	ID        string
	ChannelID string
	Trigger   string
	Success   bool
	Error     string
	CreatedAt string
}

const notificationDeliveryIDPrefix = "ndl_"

// NewNotificationDeliveryID mirrors NewNotificationChannelID's exact shape.
func NewNotificationDeliveryID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("alerting: generate notification delivery id: %w", err)
	}
	return notificationDeliveryIDPrefix + hex.EncodeToString(b), nil
}

// RecordNotificationDelivery persists one delivery attempt. Insert-only:
// a delivery record is never updated once written.
func (db *DB) RecordNotificationDelivery(ctx context.Context, d NotificationDelivery) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := db.ExecContext(ctx, `
		INSERT INTO notification_deliveries (id, channel_id, trigger_reason, success, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, d.ID, d.ChannelID, d.Trigger, boolToInt(d.Success), secretmask.Mask(d.Error), now)
	if err != nil {
		return fmt.Errorf("alerting: record notification delivery %q: %w", d.ID, err)
	}
	if p := db.onDelivery.Load(); p != nil {
		(*p)(ctx, d.ChannelID)
	}
	return nil
}

// ChannelFailStreak counts the newest deliveries that failed in a row, looking at most limit records back, and returns the latest error.
func (db *DB) ChannelFailStreak(ctx context.Context, channelID string, limit int) (int, string, error) {
	rows, err := db.ListNotificationDeliveries(ctx, channelID, limit, nil)
	if err != nil {
		return 0, "", err
	}
	streak, lastErr := 0, ""
	for _, d := range rows {
		if d.Success {
			break
		}
		if streak == 0 {
			lastErr = d.Error
		}
		streak++
	}
	return streak, lastErr, nil
}

// ListNotificationDeliveries returns up to limit records for channelID, newest first, paginated by an optional before cutoff.
func (db *DB) ListNotificationDeliveries(ctx context.Context, channelID string, limit int, before *time.Time) ([]NotificationDelivery, error) {
	query := `
		SELECT id, channel_id, trigger_reason, success, error, created_at
		FROM notification_deliveries
		WHERE channel_id = ?
	`
	args := []any{channelID}
	if before != nil {
		query += " AND created_at < ?"
		args = append(args, before.UTC().Format(time.RFC3339Nano))
	}
	query += " ORDER BY created_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("alerting: list notification deliveries for channel %q: %w", channelID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []NotificationDelivery
	for rows.Next() {
		var (
			d          NotificationDelivery
			successInt int
		)
		if err := rows.Scan(&d.ID, &d.ChannelID, &d.Trigger, &successInt, &d.Error, &d.CreatedAt); err != nil {
			return nil, fmt.Errorf("alerting: scan notification delivery row: %w", err)
		}
		d.Success = successInt != 0
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate notification delivery rows: %w", err)
	}
	return out, nil
}

// DeliveryRecorder is the narrow surface Engine and DeployDispatcher need
// to persist a delivery attempt. *DB satisfies it structurally.
type DeliveryRecorder interface {
	RecordNotificationDelivery(ctx context.Context, d NotificationDelivery) error
}

// recordDelivery never returns an error: a history write must not affect whether the send succeeded.
// An empty channelID is a no-op, for targets and rules with no attached channel.
func recordDelivery(ctx context.Context, recorder DeliveryRecorder, logger *slog.Logger, channelID, trigger string, sendErr error) {
	if channelID == "" {
		return
	}
	id, err := NewNotificationDeliveryID()
	if err != nil {
		logger.Error("alerting: generate notification delivery id failed", slog.String("error", err.Error()))
		return
	}
	errMsg := ""
	if sendErr != nil {
		errMsg = sendErr.Error()
	}
	d := NotificationDelivery{ID: id, ChannelID: channelID, Trigger: trigger, Success: sendErr == nil, Error: errMsg}
	if err := recorder.RecordNotificationDelivery(ctx, d); err != nil {
		logger.Error("alerting: record notification delivery failed",
			slog.String("channel_id", channelID), slog.String("trigger", trigger), slog.String("error", err.Error()))
	}
}
