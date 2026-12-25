package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ImageParts is what a multi-platform image tag holds in the registry (migrations/4026_multi_platform_builds.sql).
type ImageParts struct {
	// Tag is the image reference apps run, without the registry host.
	Tag     string
	AppName string
	// Ref is the tag in the registry, host included.
	Ref string
	// Digest is the image index digest.
	Digest string
	// MainPlatform is the part the control plane's own image store holds under Tag.
	MainPlatform string
	// Parts maps an os/arch to its manifest digest.
	Parts map[string]string
}

// SaveImageParts records a finished multi-platform build, replacing an earlier build of the same tag.
func (db *DB) SaveImageParts(ctx context.Context, p ImageParts) error {
	// ref: ec6120656fee
	parts, err := json.Marshal(p.Parts)
	if err != nil {
		return fmt.Errorf("store: encode image parts of %q: %w", p.Tag, err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO image_parts (tag, app_name, ref, digest, main_platform, parts, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(tag) DO UPDATE SET app_name = excluded.app_name, ref = excluded.ref, digest = excluded.digest,
			main_platform = excluded.main_platform, parts = excluded.parts, created_at = excluded.created_at
	`, p.Tag, p.AppName, p.Ref, p.Digest, p.MainPlatform, string(parts), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("store: save image parts of %q: %w", p.Tag, err)
	}
	return nil
}

// GetImageParts returns the parts of tag; found is false for an image built for one CPU type.
func (db *DB) GetImageParts(ctx context.Context, tag string) (p ImageParts, found bool, err error) {
	p.Tag = tag
	var parts string
	err = db.QueryRowContext(ctx, `SELECT app_name, ref, digest, main_platform, parts FROM image_parts WHERE tag = ?`, tag).
		Scan(&p.AppName, &p.Ref, &p.Digest, &p.MainPlatform, &parts)
	if errors.Is(err, sql.ErrNoRows) {
		return ImageParts{}, false, nil
	}
	if err != nil {
		return ImageParts{}, false, fmt.Errorf("store: get image parts of %q: %w", tag, err)
	}
	if err := json.Unmarshal([]byte(parts), &p.Parts); err != nil {
		return ImageParts{}, false, fmt.Errorf("store: decode image parts of %q: %w", tag, err)
	}
	return p, true, nil
}

// DeleteImageParts forgets the parts of tag, so a single-type rebuild is not mixed with an older part.
func (db *DB) DeleteImageParts(ctx context.Context, tag string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM image_parts WHERE tag = ?`, tag); err != nil {
		return fmt.Errorf("store: delete image parts of %q: %w", tag, err)
	}
	return nil
}
