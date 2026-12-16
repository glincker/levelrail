package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrBuildAttestationNotFound means no attestation was stored for the build.
var ErrBuildAttestationNotFound = errors.New("store: build attestation not found")

// BuildAttestation is the signed DSSE envelope of one build, kept as issued.
type BuildAttestation struct {
	AttemptID   string
	App         string
	ImageDigest string
	KeyID       string
	Envelope    string
	CreatedAt   time.Time
}

// SaveBuildAttestation stores the first envelope issued for a build and keeps it on later calls.
func (db *DB) SaveBuildAttestation(ctx context.Context, a BuildAttestation) error {
	// ref: e462d4d270f2
	if _, err := db.ExecContext(ctx, `
		INSERT INTO build_attestations (attempt_id, app_name, image_digest, key_id, envelope, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (attempt_id) DO NOTHING
	`, a.AttemptID, a.App, a.ImageDigest, a.KeyID, a.Envelope, formatTime(a.CreatedAt.UTC())); err != nil {
		return fmt.Errorf("store: save build attestation: %w", err)
	}
	return nil
}

// GetBuildAttestation returns the stored envelope of a build.
func (db *DB) GetBuildAttestation(ctx context.Context, attemptID string) (BuildAttestation, error) {
	a := BuildAttestation{AttemptID: attemptID}
	var created string
	err := db.QueryRowContext(ctx, `SELECT app_name, image_digest, key_id, envelope, created_at FROM build_attestations WHERE attempt_id = ?`, attemptID).
		Scan(&a.App, &a.ImageDigest, &a.KeyID, &a.Envelope, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrBuildAttestationNotFound
	}
	if err != nil {
		return a, fmt.Errorf("store: get build attestation: %w", err)
	}
	a.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return a, nil
}
