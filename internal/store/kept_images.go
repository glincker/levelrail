package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrKeptImageNotFound means no kept copy has this id.
var ErrKeptImageNotFound = errors.New("store: kept image not found")

// KeptImage is a verified copy of an outside image. CredentialID "" is the built-in registry.
type KeptImage struct {
	ID           string
	SourceRepo   string
	SourceDigest string
	CopyRef      string
	CopyDigest   string
	CredentialID string
	SizeBytes    int64
	// ConfigDigest is "" when the engine could not report it. Platform is os/arch[/variant].
	ConfigDigest string
	Platform     string
	CreatedAt    time.Time
	CreatedBy    string
}

// ImageUpstream is the last registry answer for one digest with one login.
type ImageUpstream struct {
	SourceRepo   string
	SourceDigest string
	CredentialID string
	// State is the last answer that settled something, given at CheckedAt.
	State string
	// ReadOK stays true once the digest was read; ReadLogin says the login did it.
	ReadOK    bool
	ReadLogin bool
	CheckedAt time.Time
	// AskedAt and AskedState are the last attempt, whatever came back.
	AskedAt    time.Time
	AskedState string
}

const keptImageColumns = `id, source_repo, source_digest, copy_ref, copy_digest, credential_id, size_bytes, config_digest, platform, created_at, created_by`

func scanKeptImage(row rowScanner) (KeptImage, error) {
	// ref: 3cb4db39c7b1
	var (
		k       KeptImage
		created int64
	)
	if err := row.Scan(&k.ID, &k.SourceRepo, &k.SourceDigest, &k.CopyRef, &k.CopyDigest, &k.CredentialID, &k.SizeBytes, &k.ConfigDigest, &k.Platform, &created, &k.CreatedBy); err != nil {
		return KeptImage{}, err
	}
	k.CreatedAt = timeFromUnix(created)
	return k, nil
}

// SaveKeptImage inserts the copy, replacing an older copy of the same source digest.
func (db *DB) SaveKeptImage(ctx context.Context, k KeptImage) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO kept_images (`+keptImageColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (source_repo, source_digest) DO UPDATE SET
			copy_ref = excluded.copy_ref, copy_digest = excluded.copy_digest, credential_id = excluded.credential_id,
			size_bytes = excluded.size_bytes, config_digest = excluded.config_digest, platform = excluded.platform,
			created_at = excluded.created_at, created_by = excluded.created_by`,
		k.ID, k.SourceRepo, k.SourceDigest, k.CopyRef, k.CopyDigest, k.CredentialID, k.SizeBytes, k.ConfigDigest, k.Platform, unixOrZero(k.CreatedAt), k.CreatedBy)
	if err != nil {
		return fmt.Errorf("store: save kept image %q: %w", k.ID, err)
	}
	return nil
}

// ListKeptImages returns every kept copy, oldest first.
func (db *DB) ListKeptImages(ctx context.Context) ([]KeptImage, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+keptImageColumns+` FROM kept_images ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list kept images: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []KeptImage
	for rows.Next() {
		k, err := scanKeptImage(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan kept image: %w", err)
		}
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate kept images: %w", err)
	}
	return out, nil
}

// GetKeptImage returns one kept copy or ErrKeptImageNotFound.
func (db *DB) GetKeptImage(ctx context.Context, id string) (KeptImage, error) {
	k, err := scanKeptImage(db.QueryRowContext(ctx, `SELECT `+keptImageColumns+` FROM kept_images WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return KeptImage{}, ErrKeptImageNotFound
	}
	if err != nil {
		return KeptImage{}, fmt.Errorf("store: get kept image %q: %w", id, err)
	}
	return k, nil
}

// DeleteKeptImage forgets one kept copy.
func (db *DB) DeleteKeptImage(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM kept_images WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete kept image %q: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrKeptImageNotFound, "delete kept image %q", id)
}

// SaveImageUpstream inserts or replaces the answer for (repo, digest, login).
func (db *DB) SaveImageUpstream(ctx context.Context, u ImageUpstream) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO image_upstream (source_repo, source_digest, credential_id, state, read_ok, read_login, checked_at, asked_at, asked_state)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (source_repo, source_digest, credential_id) DO UPDATE SET
			state = excluded.state, read_ok = excluded.read_ok, read_login = excluded.read_login,
			checked_at = excluded.checked_at, asked_at = excluded.asked_at, asked_state = excluded.asked_state`,
		u.SourceRepo, u.SourceDigest, u.CredentialID, u.State, boolToInt(u.ReadOK), boolToInt(u.ReadLogin),
		unixOrZero(u.CheckedAt), unixOrZero(u.AskedAt), u.AskedState)
	if err != nil {
		return fmt.Errorf("store: save upstream state of %q: %w", u.SourceRepo, err)
	}
	return nil
}

// ListImageUpstream returns every stored registry answer.
func (db *DB) ListImageUpstream(ctx context.Context) ([]ImageUpstream, error) {
	rows, err := db.QueryContext(ctx, `SELECT source_repo, source_digest, credential_id, state, read_ok, read_login, checked_at, asked_at, asked_state FROM image_upstream`)
	if err != nil {
		return nil, fmt.Errorf("store: list upstream states: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ImageUpstream
	for rows.Next() {
		var (
			u              ImageUpstream
			checked, asked int64
		)
		if err := rows.Scan(&u.SourceRepo, &u.SourceDigest, &u.CredentialID, &u.State, &u.ReadOK, &u.ReadLogin, &checked, &asked, &u.AskedState); err != nil {
			return nil, fmt.Errorf("store: scan upstream state: %w", err)
		}
		u.CheckedAt, u.AskedAt = timeFromUnix(checked), timeFromUnix(asked)
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate upstream states: %w", err)
	}
	return out, nil
}
