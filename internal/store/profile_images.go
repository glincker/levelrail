package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrOrgBannerImageNotFound is returned when an organization has no uploaded banner.
	ErrOrgBannerImageNotFound = errors.New("store: organization has no banner image")
	// ErrUserAvatarNotFound is returned when a user has no uploaded photo.
	ErrUserAvatarNotFound = errors.New("store: user has no avatar")
)

// SetOrganizationBannerImage stores the banner and records its hash on the organization.
func (db *DB) SetOrganizationBannerImage(ctx context.Context, orgID string, a OrgAvatar) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set organization banner image: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO organization_banners (org_id, mime, bytes, sha, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(org_id) DO UPDATE SET mime = excluded.mime, bytes = excluded.bytes, sha = excluded.sha, updated_at = excluded.updated_at`,
		orgID, a.Mime, a.Bytes, a.SHA, now); err != nil {
		return fmt.Errorf("store: set organization banner image: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE organizations SET banner_sha = ?, updated_at = ? WHERE id = ?`, a.SHA, now, orgID); err != nil {
		return fmt.Errorf("store: set organization banner image: %w", err)
	}
	return tx.Commit()
}

// GetOrganizationBannerImage returns the banner or ErrOrgBannerImageNotFound.
func (db *DB) GetOrganizationBannerImage(ctx context.Context, orgID string) (OrgAvatar, error) {
	var a OrgAvatar
	err := db.QueryRowContext(ctx, `SELECT mime, bytes, sha, updated_at FROM organization_banners WHERE org_id = ?`, orgID).
		Scan(&a.Mime, &a.Bytes, &a.SHA, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return OrgAvatar{}, ErrOrgBannerImageNotFound
	}
	if err != nil {
		return OrgAvatar{}, fmt.Errorf("store: get organization banner image: %w", err)
	}
	return a, nil
}

// DeleteOrganizationBannerImage removes the banner, or returns ErrOrgBannerImageNotFound.
func (db *DB) DeleteOrganizationBannerImage(ctx context.Context, orgID string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete organization banner image: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM organization_banners WHERE org_id = ?`, orgID)
	if err != nil {
		return fmt.Errorf("store: delete organization banner image: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrOrgBannerImageNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE organizations SET banner_sha = '', updated_at = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339), orgID); err != nil {
		return fmt.Errorf("store: delete organization banner image: %w", err)
	}
	return tx.Commit()
}

// SetUserAvatar stores the user's own photo, replacing any earlier one.
func (db *DB) SetUserAvatar(ctx context.Context, userID string, a OrgAvatar) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO user_avatars (user_id, mime, bytes, small, sha, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET mime = excluded.mime, bytes = excluded.bytes, small = excluded.small, sha = excluded.sha, updated_at = excluded.updated_at`,
		userID, a.Mime, a.Bytes, a.Small, a.SHA, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: set user avatar: %w", err)
	}
	return nil
}

// GetUserAvatar returns the photo or ErrUserAvatarNotFound. Only the asked size is read, into Bytes;
// a photo stored before small copies existed answers with the large one.
func (db *DB) GetUserAvatar(ctx context.Context, userID string, small bool) (OrgAvatar, error) {
	var a OrgAvatar
	query := `SELECT mime, bytes, sha, updated_at FROM user_avatars WHERE user_id = ?`
	if small {
		query = `SELECT mime, COALESCE(small, bytes), sha, updated_at FROM user_avatars WHERE user_id = ?`
	}
	err := db.QueryRowContext(ctx, query, userID).
		Scan(&a.Mime, &a.Bytes, &a.SHA, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return OrgAvatar{}, ErrUserAvatarNotFound
	}
	if err != nil {
		return OrgAvatar{}, fmt.Errorf("store: get user avatar: %w", err)
	}
	return a, nil
}

// UserAvatarSHA returns the photo's hash without reading the image, or ErrUserAvatarNotFound.
func (db *DB) UserAvatarSHA(ctx context.Context, userID string) (string, error) {
	var sha string
	err := db.QueryRowContext(ctx, `SELECT sha FROM user_avatars WHERE user_id = ?`, userID).Scan(&sha)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrUserAvatarNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: user avatar sha: %w", err)
	}
	return sha, nil
}

// DeleteUserAvatar removes the photo, or returns ErrUserAvatarNotFound.
func (db *DB) DeleteUserAvatar(ctx context.Context, userID string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM user_avatars WHERE user_id = ?`, userID)
	if err != nil {
		return fmt.Errorf("store: delete user avatar: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserAvatarNotFound
	}
	return nil
}
