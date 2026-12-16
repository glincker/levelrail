package store

import (
	"context"
	"fmt"
)

// BrandOverrides is the stored brand edit row. It mirrors BrandOverrides field for field
// so the store never imports the brand package.
type BrandOverrides struct {
	Name             string
	PrimaryColor     string
	PrimaryColorDark string
	LogoSVG          string
	SupportURL       string
	SupportEmail     string
	DocsURL          string
	DiscussionsURL   string
}

// GetBrandOverrides returns the stored brand edits; empty fields inherit the brand file.
func (db *DB) GetBrandOverrides(ctx context.Context) (BrandOverrides, error) {
	var o BrandOverrides
	err := db.QueryRowContext(ctx, `SELECT name, primary_color, primary_color_dark, logo_svg, support_url, support_email, docs_url, discussions_url
		FROM brand_overrides WHERE id = 1`).Scan(&o.Name, &o.PrimaryColor, &o.PrimaryColorDark, &o.LogoSVG, &o.SupportURL, &o.SupportEmail, &o.DocsURL, &o.DiscussionsURL)
	if err != nil {
		return BrandOverrides{}, fmt.Errorf("store: get brand overrides: %w", err)
	}
	return o, nil
}

// SetBrandOverrides replaces the stored brand edits. The caller validates them.
func (db *DB) SetBrandOverrides(ctx context.Context, o BrandOverrides) error {
	_, err := db.ExecContext(ctx, `UPDATE brand_overrides SET name = ?, primary_color = ?, primary_color_dark = ?, logo_svg = ?,
		support_url = ?, support_email = ?, docs_url = ?, discussions_url = ? WHERE id = 1`,
		o.Name, o.PrimaryColor, o.PrimaryColorDark, o.LogoSVG, o.SupportURL, o.SupportEmail, o.DocsURL, o.DiscussionsURL)
	if err != nil {
		return fmt.Errorf("store: set brand overrides: %w", err)
	}
	return nil
}
