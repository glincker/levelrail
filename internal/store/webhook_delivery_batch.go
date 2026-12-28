package store

import (
	"context"
	"fmt"
)

// ListRecentWebhookVerdicts returns the newest perService deliveries of every app with a git source,
// newest first, in one query. Only ServiceName, SignatureValid and Matched are set.
func (db *DB) ListRecentWebhookVerdicts(ctx context.Context, perService int) (map[string][]WebhookDelivery, error) {
	// ref: 9f758d371677
	rows, err := db.QueryContext(ctx, `
		SELECT service_name, signature_valid, matched FROM (
			SELECT service_name, signature_valid, matched,
				ROW_NUMBER() OVER (PARTITION BY service_name ORDER BY received_at DESC) AS n
			FROM webhook_deliveries
			WHERE service_name IN (SELECT service_name FROM service_git_sources)
		) WHERE n <= ? ORDER BY service_name, n`, perService)
	if err != nil {
		return nil, fmt.Errorf("store: list recent webhook verdicts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]WebhookDelivery{}
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(&d.ServiceName, &d.SignatureValid, &d.Matched); err != nil {
			return nil, fmt.Errorf("store: scan webhook verdict: %w", err)
		}
		out[d.ServiceName] = append(out[d.ServiceName], d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate webhook verdicts: %w", err)
	}
	return out, nil
}
