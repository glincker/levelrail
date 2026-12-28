package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrSecretRequestNotFound covers an unknown, used, revoked and expired request alike.
var ErrSecretRequestNotFound = errors.New("store: secret request not found")

// SecretRequest asks someone for named secret values of one app. It never holds a value.
type SecretRequest struct {
	ID        string
	TokenHash string
	App       string
	Fields    []string
	Note      string
	OwnerType string
	OwnerID   string
	OwnerName string
	CreatedAt time.Time
	ExpiresAt time.Time
}

const secretRequestColumns = `id, app_name, fields, note, owner_type, owner_id, owner_name, created_at, expires_at` //nolint:gosec // column names, not a credential

// CreateSecretRequest stores a new request.
func (db *DB) CreateSecretRequest(ctx context.Context, s SecretRequest) error {
	// ref: 367367826238
	fields, err := json.Marshal(s.Fields)
	if err != nil {
		return fmt.Errorf("store: encode secret request fields: %w", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO secret_requests (id, token_hash, app_name, fields, note, owner_type, owner_id, owner_name, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, s.ID, s.TokenHash, s.App, string(fields), s.Note, s.OwnerType, s.OwnerID, s.OwnerName,
		s.CreatedAt.UnixNano(), s.ExpiresAt.UnixNano()); err != nil {
		return fmt.Errorf("store: create secret request: %w", err)
	}
	return nil
}

func scanSecretRequest(row interface{ Scan(...any) error }) (SecretRequest, error) {
	var s SecretRequest
	var fields string
	var created, expires int64
	if err := row.Scan(&s.ID, &s.App, &fields, &s.Note, &s.OwnerType, &s.OwnerID, &s.OwnerName, &created, &expires); err != nil {
		return SecretRequest{}, err
	}
	if err := json.Unmarshal([]byte(fields), &s.Fields); err != nil {
		return SecretRequest{}, fmt.Errorf("store: decode secret request fields: %w", err)
	}
	s.CreatedAt = time.Unix(0, created).UTC()
	s.ExpiresAt = time.Unix(0, expires).UTC()
	return s, nil
}

func oneSecretRequest(row *sql.Row) (SecretRequest, error) {
	s, err := scanSecretRequest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return SecretRequest{}, ErrSecretRequestNotFound
	}
	if err != nil {
		return SecretRequest{}, fmt.Errorf("store: read secret request: %w", err)
	}
	return s, nil
}

// PeekSecretRequest returns a live request without using it, so link previews do not burn it.
func (db *DB) PeekSecretRequest(ctx context.Context, tokenHash string, now time.Time) (SecretRequest, error) {
	return oneSecretRequest(db.QueryRowContext(ctx, `SELECT `+secretRequestColumns+`
		FROM secret_requests WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`, tokenHash, now.UnixNano()))
}

// ClaimSecretRequest marks a live request used; of two concurrent submits only one gets the row.
func (db *DB) ClaimSecretRequest(ctx context.Context, tokenHash string, now time.Time) (SecretRequest, error) {
	return oneSecretRequest(db.QueryRowContext(ctx, `UPDATE secret_requests SET used_at = ?
		WHERE token_hash = ? AND used_at IS NULL AND expires_at > ? RETURNING `+secretRequestColumns,
		now.UnixNano(), tokenHash, now.UnixNano()))
}

// ReleaseSecretRequest reopens a claimed request whose values could not be saved.
func (db *DB) ReleaseSecretRequest(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `UPDATE secret_requests SET used_at = NULL WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: release secret request: %w", err)
	}
	return nil
}

// ListSecretRequests returns an app's open requests, newest first.
func (db *DB) ListSecretRequests(ctx context.Context, app string, now time.Time) ([]SecretRequest, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+secretRequestColumns+` FROM secret_requests
		WHERE app_name = ? AND used_at IS NULL AND expires_at > ? ORDER BY created_at DESC, id LIMIT 200`, app, now.UnixNano())
	if err != nil {
		return nil, fmt.Errorf("store: list secret requests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SecretRequest
	for rows.Next() {
		s, err := scanSecretRequest(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan secret request: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// RevokeSecretRequest deletes one of an app's requests.
func (db *DB) RevokeSecretRequest(ctx context.Context, app, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM secret_requests WHERE id = ? AND app_name = ?`, id, app)
	if err != nil {
		return fmt.Errorf("store: revoke secret request: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSecretRequestNotFound
	}
	return nil
}

// PurgeSecretRequests deletes expired requests; used ones age out the same way.
func (db *DB) PurgeSecretRequests(ctx context.Context, now time.Time) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM secret_requests WHERE expires_at <= ?`, now.UnixNano()); err != nil {
		return fmt.Errorf("store: purge secret requests: %w", err)
	}
	return nil
}
