package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrTrustAnchorExists is returned when the same certificate is already trusted.
var ErrTrustAnchorExists = errors.New("store: trust anchor already exists")

// TrustAnchor is one operator supplied root CA certificate. It is public data, never a key.
type TrustAnchor struct {
	ID, Name, PEM, Fingerprint, Subject, CreatedBy string
	NotAfter, CreatedAt                            time.Time
}

// SaveTrustAnchor inserts a new anchor; a duplicate fingerprint returns ErrTrustAnchorExists.
func (db *DB) SaveTrustAnchor(ctx context.Context, a TrustAnchor) error {
	// ref: 32211b215ce4
	_, err := db.ExecContext(ctx, `INSERT INTO tls_trust_anchors
		(id, name, pem, fingerprint, subject, not_after, created_at, created_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Name, a.PEM, a.Fingerprint, a.Subject, a.NotAfter.Unix(), a.CreatedAt.Unix(), a.CreatedBy)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return ErrTrustAnchorExists
		}
		return fmt.Errorf("store: save trust anchor: %w", err)
	}
	return nil
}

// ListTrustAnchors returns every anchor, oldest first.
func (db *DB) ListTrustAnchors(ctx context.Context) ([]TrustAnchor, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name, pem, fingerprint, subject, not_after, created_at, created_by
		FROM tls_trust_anchors ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list trust anchors: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []TrustAnchor{}
	for rows.Next() {
		var a TrustAnchor
		var notAfter, created int64
		if err := rows.Scan(&a.ID, &a.Name, &a.PEM, &a.Fingerprint, &a.Subject, &notAfter, &created, &a.CreatedBy); err != nil {
			return nil, fmt.Errorf("store: scan trust anchor: %w", err)
		}
		a.NotAfter, a.CreatedAt = time.Unix(notAfter, 0).UTC(), time.Unix(created, 0).UTC()
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list trust anchors: %w", err)
	}
	return out, nil
}

// DeleteTrustAnchor removes one anchor and reports whether it existed.
func (db *DB) DeleteTrustAnchor(ctx context.Context, id string) (bool, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM tls_trust_anchors WHERE id = ?`, id)
	if err != nil {
		return false, fmt.Errorf("store: delete trust anchor: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("store: delete trust anchor: %w", err)
	}
	return n > 0, nil
}
