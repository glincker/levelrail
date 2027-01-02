package store

import (
	"context"
	"fmt"
	"time"
)

// WebhookInboxPending is the waiting webhooks of one app incarnation.
type WebhookInboxPending struct {
	AppName     string
	Incarnation string
	Count       int
	Oldest      time.Time
}

// ListWebhookInboxPending counts undelivered webhooks per app incarnation, without content.
func (db *DB) ListWebhookInboxPending(ctx context.Context) ([]WebhookInboxPending, error) {
	// ref: 22ea091ac36a
	rows, err := db.QueryContext(ctx, `SELECT app_name, incarnation, COUNT(*), MIN(received_at) FROM webhook_inbox_deliveries
		WHERE status <> ? GROUP BY app_name, incarnation ORDER BY app_name, incarnation`, WebhookDeliveryDelivered)
	if err != nil {
		return nil, fmt.Errorf("store: list waiting webhooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []WebhookInboxPending
	for rows.Next() {
		var p WebhookInboxPending
		var oldest int64
		if err := rows.Scan(&p.AppName, &p.Incarnation, &p.Count, &oldest); err != nil {
			return nil, fmt.Errorf("store: read waiting webhooks: %w", err)
		}
		p.Oldest = time.Unix(0, oldest).UTC()
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list waiting webhooks: %w", err)
	}
	return out, nil
}
