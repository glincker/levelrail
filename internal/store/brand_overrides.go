package store

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/brand"
)

// GetBrandOverrides returns the stored brand edits; empty fields inherit the brand file.
func (db *DB) GetBrandOverrides(ctx context.Context) (brand.Overrides, error) {
	var o brand.Overrides
	err := db.QueryRowContext(ctx, `SELECT name, primary_color, primary_color_dark, logo_svg, support_url, support_email, docs_url, discussions_url
		FROM brand_overrides WHERE id = 1`).Scan(&o.Name, &o.PrimaryColor, &o.PrimaryColorDark, &o.LogoSVG, &o.SupportURL, &o.SupportEmail, &o.DocsURL, &o.DiscussionsURL)
	if err != nil {
		return brand.Overrides{}, fmt.Errorf("store: get brand overrides: %w", err)
	}
	return o, nil
}

// SetBrandOverrides replaces the stored brand edits. The caller validates them.
func (db *DB) SetBrandOverrides(ctx context.Context, o brand.Overrides) error {
	_, err := db.ExecContext(ctx, `UPDATE brand_overrides SET name = ?, primary_color = ?, primary_color_dark = ?, logo_svg = ?,
		support_url = ?, support_email = ?, docs_url = ?, discussions_url = ? WHERE id = 1`,
		o.Name, o.PrimaryColor, o.PrimaryColorDark, o.LogoSVG, o.SupportURL, o.SupportEmail, o.DocsURL, o.DiscussionsURL)
	if err != nil {
		return fmt.Errorf("store: set brand overrides: %w", err)
	}
	return nil
}
