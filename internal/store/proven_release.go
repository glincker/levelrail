package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SetProvenRelease records the release of serviceName that passed the
// stability gate; an empty fingerprint forgets it.
func (db *DB) SetProvenRelease(ctx context.Context, serviceName, fingerprint string) error {
	// ref: 9b8e6aac69fa
	var err error
	if fingerprint == "" {
		_, err = db.ExecContext(ctx, `DELETE FROM app_proven_releases WHERE service_name = ?`, serviceName)
	} else {
		_, err = db.ExecContext(ctx, `
			INSERT INTO app_proven_releases (service_name, fingerprint, proven_at) VALUES (?, ?, ?)
			ON CONFLICT(service_name) DO UPDATE SET fingerprint = excluded.fingerprint, proven_at = excluded.proven_at`,
			serviceName, fingerprint, time.Now().UTC().Format(time.RFC3339))
	}
	if err != nil {
		return fmt.Errorf("store: set proven release for %q: %w", serviceName, err)
	}
	return nil
}

// ProvenRelease returns serviceName's proven fingerprint, "" when none.
func (db *DB) ProvenRelease(ctx context.Context, serviceName string) (string, error) {
	var fp string
	err := db.QueryRowContext(ctx, `SELECT fingerprint FROM app_proven_releases WHERE service_name = ?`, serviceName).Scan(&fp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: proven release for %q: %w", serviceName, err)
	}
	return fp, nil
}
