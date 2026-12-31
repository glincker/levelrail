package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// WrappedServiceDEK is one stored wrapped data key and its owner: an app, or "terminal recording <id>".
type WrappedServiceDEK struct {
	ServiceName string
	Wrapped     []byte
}

// WrappedDEKs returns every stored wrapped DEK in a stable order, so a key
// check gives the same answer on every run.
func (db *DB) WrappedDEKs(ctx context.Context) ([]WrappedServiceDEK, error) {
	return wrappedDEKs(ctx, db.DB)
}

// WrappedDEKsFile reads the same rows from a database file opened read only, such as a restore snapshot.
func WrappedDEKsFile(ctx context.Context, path string) ([]WrappedServiceDEK, error) {
	// A URL keeps spaces, '?' and '#' in the path from being read as URI syntax;
	// a Windows path needs forward slashes and a leading slash before the drive letter.
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "mode=ro"}
	conn, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("store: open snapshot: %w", err)
	}
	defer func() { _ = conn.Close() }()
	return wrappedDEKs(ctx, conn)
}

func wrappedDEKs(ctx context.Context, q *sql.DB) ([]WrappedServiceDEK, error) {
	out, err := queryWrappedDEKs(ctx, q, `SELECT service_name, wrapped_dek FROM service_secrets ORDER BY service_name`)
	if err != nil {
		return nil, err
	}
	// A backup taken by an older version has no recordings table.
	var tables int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'terminal_recordings'`).Scan(&tables); err != nil {
		return nil, fmt.Errorf("store: list wrapped DEKs: %w", err)
	}
	if tables == 0 {
		return out, nil
	}
	recordings, err := queryWrappedDEKs(ctx, q, `SELECT 'terminal recording ' || id, wrapped_key FROM terminal_recordings ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return append(out, recordings...), nil
}

func queryWrappedDEKs(ctx context.Context, q *sql.DB, query string) ([]WrappedServiceDEK, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("store: list wrapped DEKs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []WrappedServiceDEK
	for rows.Next() {
		var w WrappedServiceDEK
		if err := rows.Scan(&w.ServiceName, &w.Wrapped); err != nil {
			return nil, fmt.Errorf("store: list wrapped DEKs: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list wrapped DEKs: %w", err)
	}
	return out, nil
}

// RecordMasterKeyMissing records that masterFP was generated while wrapped DEKs already existed.
func (db *DB) RecordMasterKeyMissing(ctx context.Context, masterFP string, at time.Time) error {
	_, err := db.ExecContext(ctx, `INSERT INTO master_key_missing (id, master_fp, detected_at) VALUES (1, ?, ?)
		ON CONFLICT (id) DO UPDATE SET master_fp = excluded.master_fp, detected_at = excluded.detected_at`,
		masterFP, at.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: record missing master key: %w", err)
	}
	return nil
}

// MasterKeyMissingFP returns the fingerprint of the key generated over existing secrets, or "" when none was.
func (db *DB) MasterKeyMissingFP(ctx context.Context) (string, error) {
	var fp string
	err := db.QueryRowContext(ctx, `SELECT master_fp FROM master_key_missing WHERE id = 1`).Scan(&fp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read missing master key record: %w", err)
	}
	return fp, nil
}
