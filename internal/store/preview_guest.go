package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// previewHostFrom joins a preview to the host it really serves: a failed row may name one it never got.
// A host with its own auth gate is left out, that gate has its own rules.
const previewHostFrom = ` FROM preview_environments p
	JOIN service_domains d ON d.domain = p.domain
	WHERE (d.service_name = p.preview_app_id OR d.service_name IN (SELECT name FROM desired_services WHERE app_id = p.preview_app_id))
	AND NOT EXISTS (SELECT 1 FROM domain_auth_gate g WHERE g.domain = p.domain AND g.enabled = 1)`

// PreviewAppForHost returns the preview app id whose guest links may open host.
func (db *DB) PreviewAppForHost(ctx context.Context, host string) (string, bool, error) {
	var app string
	err := db.QueryRowContext(ctx, `SELECT p.preview_app_id`+previewHostFrom+` AND p.domain = ?`, host).Scan(&app)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: preview of host %q: %w", host, err)
	}
	return app, true, nil
}

// ListPreviewGuestHosts returns every preview host with a guest link that is live at now.
func (db *DB) ListPreviewGuestHosts(ctx context.Context, now time.Time) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT p.domain`+previewHostFrom+`
		AND EXISTS (SELECT 1 FROM app_guest_links l WHERE l.app = p.preview_app_id AND l.revoked_at = '' AND l.expires_at > ?)
		ORDER BY p.domain`, gateTime(now))
	if err != nil {
		return nil, fmt.Errorf("store: list preview guest hosts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, fmt.Errorf("store: scan preview guest host: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
