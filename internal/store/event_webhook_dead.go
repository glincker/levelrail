package store

import (
	"context"
	"fmt"
)

// DeadEventWebhook summarizes the given-up deliveries of one webhook.
type DeadEventWebhook struct {
	WebhookID string
	Name      string
	Count     int
	LastError string
}

// DeadEventDeliveries returns one row per webhook holding dead deliveries, ordered by name.
func (db *DB) DeadEventDeliveries(ctx context.Context) ([]DeadEventWebhook, error) {
	// ref: 18d1faf7fcad
	rows, err := db.QueryContext(ctx, `SELECT w.id, w.name, COUNT(*),
		(SELECT l.last_error FROM event_webhook_deliveries l WHERE l.webhook_id = w.id AND l.state = ? ORDER BY l.updated_at DESC, l.id DESC LIMIT 1)
		FROM event_webhook_deliveries d JOIN event_webhooks w ON w.id = d.webhook_id
		WHERE d.state = ? GROUP BY w.id, w.name ORDER BY w.name`, EventDeliveryDead, EventDeliveryDead)
	if err != nil {
		return nil, fmt.Errorf("store: count dead event deliveries: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeadEventWebhook
	for rows.Next() {
		var d DeadEventWebhook
		if err := rows.Scan(&d.WebhookID, &d.Name, &d.Count, &d.LastError); err != nil {
			return nil, fmt.Errorf("store: scan dead event deliveries: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
