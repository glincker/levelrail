package store

import (
	"context"
	"fmt"
	"time"
)

// WellKnownFile is one security.txt or app link file of an app's domain.
type WellKnownFile struct {
	App       string
	Domain    string
	Kind      string
	Content   string
	UpdatedAt time.Time
}

// ListWellKnownFiles returns the files app set on domain, ordered by kind.
func (db *DB) ListWellKnownFiles(ctx context.Context, app, domain string) ([]WellKnownFile, error) {
	// ref: e0c4a23a0d1b
	return db.queryWellKnownFiles(ctx, `SELECT app, domain, kind, content, updated_at FROM app_wellknown_files
		WHERE app = ? AND domain = ? ORDER BY kind`, app, domain)
}

// ListAllWellKnownFiles returns every file, for the ingress to build routes from.
func (db *DB) ListAllWellKnownFiles(ctx context.Context) ([]WellKnownFile, error) {
	return db.queryWellKnownFiles(ctx, `SELECT app, domain, kind, content, updated_at FROM app_wellknown_files
		ORDER BY domain, app, kind`)
}

func (db *DB) queryWellKnownFiles(ctx context.Context, query string, args ...any) ([]WellKnownFile, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list well-known files: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []WellKnownFile
	for rows.Next() {
		var f WellKnownFile
		var updated string
		if err := rows.Scan(&f.App, &f.Domain, &f.Kind, &f.Content, &updated); err != nil {
			return nil, fmt.Errorf("store: scan well-known file: %w", err)
		}
		if f.UpdatedAt, err = time.Parse(time.RFC3339, updated); err != nil {
			return nil, fmt.Errorf("store: parse well-known file time: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate well-known files: %w", err)
	}
	return out, nil
}

// SetWellKnownFile stores or replaces one file; the caller validates it first.
func (db *DB) SetWellKnownFile(ctx context.Context, f WellKnownFile) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO app_wellknown_files (app, domain, kind, content, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (app, domain, kind) DO UPDATE SET content = excluded.content, updated_at = excluded.updated_at
	`, f.App, f.Domain, f.Kind, f.Content, f.UpdatedAt.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: set well-known file: %w", err)
	}
	return nil
}

// DeleteWellKnownFile removes one file; removing a missing one is not an error.
func (db *DB) DeleteWellKnownFile(ctx context.Context, app, domain, kind string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM app_wellknown_files WHERE app = ? AND domain = ? AND kind = ?`, app, domain, kind)
	if err != nil {
		return fmt.Errorf("store: delete well-known file: %w", err)
	}
	return nil
}
