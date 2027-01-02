package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// StatusSubPage is an extra status page. CustomDomain is always empty: only the default page has one.
type StatusSubPage struct {
	ID        string
	Slug      string
	CreatedAt time.Time
	StatusPageSettings
}

// Sentinel errors for extra status pages.
var (
	ErrStatusPageNotFound  = errors.New("store: status page not found")
	ErrStatusPageSlugTaken = errors.New("store: status page slug is already used")
	ErrStatusPageInUse     = errors.New("store: status page still has components")
	ErrStatusComponentUsed = errors.New("store: status component is on another page")
)

const statusPageColumns = `SELECT id, slug, enabled, title, description, accent, logo_url, about, website,
	noindex, show_powered_by, password_hash, created_at, updated_at FROM status_pages`

func scanStatusSubPage(scan func(dest ...any) error) (StatusSubPage, error) {
	// ref: be6b1c5b2fb4
	var (
		p                         StatusSubPage
		enabled, noindex, powered int
		created, updated          string
	)
	if err := scan(&p.ID, &p.Slug, &enabled, &p.Title, &p.Description, &p.Accent, &p.LogoURL, &p.About, &p.Website,
		&noindex, &powered, &p.PasswordHash, &created, &updated); err != nil {
		return StatusSubPage{}, err
	}
	p.Enabled, p.NoIndex, p.PoweredBy = enabled != 0, noindex != 0, powered != 0
	var err error
	if p.CreatedAt, err = parseStatusTime(created); err != nil {
		return StatusSubPage{}, err
	}
	if p.UpdatedAt, err = parseStatusTime(updated); err != nil {
		return StatusSubPage{}, err
	}
	return p, nil
}

// ListStatusPages returns the extra pages by slug.
func (db *DB) ListStatusPages(ctx context.Context) ([]StatusSubPage, error) {
	rows, err := db.QueryContext(ctx, statusPageColumns+` ORDER BY slug`)
	if err != nil {
		return nil, fmt.Errorf("store: list status pages: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read errors surface from rows.Err
	var out []StatusSubPage
	for rows.Next() {
		p, err := scanStatusSubPage(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan status page: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list status pages: %w", err)
	}
	return out, nil
}

func (db *DB) statusPageBy(ctx context.Context, column, value string) (StatusSubPage, error) {
	p, err := scanStatusSubPage(db.QueryRowContext(ctx, statusPageColumns+` WHERE `+column+` = ?`, value).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return StatusSubPage{}, ErrStatusPageNotFound
	}
	if err != nil {
		return StatusSubPage{}, fmt.Errorf("store: get status page: %w", err)
	}
	return p, nil
}

// GetStatusPage returns one extra page by id.
func (db *DB) GetStatusPage(ctx context.Context, id string) (StatusSubPage, error) {
	return db.statusPageBy(ctx, "id", id)
}

// GetStatusPageBySlug returns one extra page by its public slug.
func (db *DB) GetStatusPageBySlug(ctx context.Context, slug string) (StatusSubPage, error) {
	return db.statusPageBy(ctx, "slug", slug)
}

// SaveStatusPage inserts or updates an extra page by id.
func (db *DB) SaveStatusPage(ctx context.Context, p StatusSubPage) error {
	flag := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	now := statusTime(time.Now())
	created := now
	if !p.CreatedAt.IsZero() {
		created = statusTime(p.CreatedAt)
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO status_pages (id, slug, enabled, title, description, accent, logo_url, about, website,
			noindex, show_powered_by, password_hash, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET slug = excluded.slug, enabled = excluded.enabled, title = excluded.title,
			description = excluded.description, accent = excluded.accent, logo_url = excluded.logo_url,
			about = excluded.about, website = excluded.website, noindex = excluded.noindex,
			show_powered_by = excluded.show_powered_by, password_hash = excluded.password_hash, updated_at = excluded.updated_at`,
		p.ID, p.Slug, flag(p.Enabled), p.Title, p.Description, p.Accent, p.LogoURL, p.About, p.Website,
		flag(p.NoIndex), flag(p.PoweredBy), p.PasswordHash, created, now)
	if err != nil {
		if strings.Contains(err.Error(), "status_pages.slug") {
			return ErrStatusPageSlugTaken
		}
		return fmt.Errorf("store: save status page: %w", err)
	}
	return nil
}

// DeleteStatusPage removes an extra page, refusing while live components are on it. Rows of
// already deleted components stay, so their past incidents remain hidden from the default page.
func (db *DB) DeleteStatusPage(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM status_pages WHERE id = ? AND NOT EXISTS (
		SELECT 1 FROM status_page_components m JOIN status_components c ON c.id = m.component_id WHERE m.page_id = ?)`, id, id)
	if err != nil {
		return fmt.Errorf("store: delete status page: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete status page: %w", err)
	}
	if n > 0 {
		// Its webhooks have nothing left to report, so they are paused for the operator to remove.
		if _, err := db.ExecContext(ctx, `UPDATE status_webhooks SET paused = 1, paused_reason = 'status page deleted' WHERE page_id = ?`, id); err != nil {
			return fmt.Errorf("store: pause status page webhooks: %w", err)
		}
		return nil
	}
	if _, err := db.GetStatusPage(ctx, id); err != nil {
		return err
	}
	return ErrStatusPageInUse
}

// StatusComponentPages maps component id to the extra page that owns it. Unlisted ids are on the default page.
func (db *DB) StatusComponentPages(ctx context.Context) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT component_id, page_id FROM status_page_components`)
	if err != nil {
		return nil, fmt.Errorf("store: list status page components: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read errors surface from rows.Err
	out := map[string]string{}
	for rows.Next() {
		var c, p string
		if err := rows.Scan(&c, &p); err != nil {
			return nil, fmt.Errorf("store: scan status page component: %w", err)
		}
		out[c] = p
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list status page components: %w", err)
	}
	return out, nil
}

// SetStatusPageComponents replaces the live components of a page. A component on another page is
// refused rather than moved, so one page never takes over another's history by accident.
func (db *DB) SetStatusPageComponents(ctx context.Context, pageID string, ids []string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set status page components: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	var found int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM status_pages WHERE id = ?`, pageID).Scan(&found); err != nil {
		return fmt.Errorf("store: set status page components: %w", err)
	}
	if found == 0 {
		return ErrStatusPageNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM status_page_components WHERE page_id = ?
		AND component_id IN (SELECT id FROM status_components)`, pageID); err != nil {
		return fmt.Errorf("store: set status page components: %w", err)
	}
	for _, id := range ids {
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM status_components WHERE id = ?`, id).Scan(&found); err != nil {
			return fmt.Errorf("store: set status page components: %w", err)
		}
		if found == 0 {
			return ErrStatusComponentNotFound
		}
		var owner string
		err := tx.QueryRowContext(ctx, `SELECT page_id FROM status_page_components WHERE component_id = ?`, id).Scan(&owner)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if _, err := tx.ExecContext(ctx, `INSERT INTO status_page_components (component_id, page_id) VALUES (?, ?)`, id, pageID); err != nil {
				return fmt.Errorf("store: set status page components: %w", err)
			}
		case err != nil:
			return fmt.Errorf("store: set status page components: %w", err)
		case owner != pageID:
			return ErrStatusComponentUsed
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set status page components: %w", err)
	}
	return nil
}
