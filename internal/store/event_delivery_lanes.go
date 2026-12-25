package store

import (
	"context"
	"fmt"
)

// ListDueEventWebhookIDs returns the webhooks that have at least one delivery whose time has come.
func (db *DB) ListDueEventWebhookIDs(ctx context.Context, now string) ([]string, error) {
	// ref: ab212ef3971d
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT webhook_id FROM event_webhook_deliveries WHERE state = ? AND next_attempt_at <= ? ORDER BY webhook_id`,
		EventDeliveryPending, now)
	if err != nil {
		return nil, fmt.Errorf("store: list due event webhooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan due event webhook: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ListDueEventDeliveriesFor returns one webhook's due deliveries, oldest first.
func (db *DB) ListDueEventDeliveriesFor(ctx context.Context, webhookID, now string, limit int) ([]EventWebhookDelivery, error) {
	return db.queryEventDeliveries(ctx, `WHERE webhook_id = ? AND state = ? AND next_attempt_at <= ? ORDER BY next_attempt_at, created_at LIMIT ?`,
		webhookID, EventDeliveryPending, now, limit)
}
