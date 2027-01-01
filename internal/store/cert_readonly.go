package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"
)

// ErrCertStorageReadOnly is returned by every write or lock call on a ReadOnlyCertStore.
var ErrCertStorageReadOnly = errors.New("store: certificate storage is open read only")

// ReadOnlyCertStore reads stored certificates without migrating or writing the database.
// Writes and locks fail, so no certificate order can start through it.
type ReadOnlyCertStore struct{ db *DB }

// OpenReadOnlyCertStore opens the database file at path read only. It never creates the file;
// a missing or damaged file surfaces as an error on the first read.
func OpenReadOnlyCertStore(path string) (*ReadOnlyCertStore, error) {
	// ref: 03bae1590388
	// The file URL needs an absolute path; a relative data dir would otherwise resolve from the root.
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("store: resolve certificate storage path: %w", err)
	}
	conn, err := openSnapshotFile(abs, true)
	if err != nil {
		return nil, fmt.Errorf("store: open certificate storage read only: %w", err)
	}
	// One connection, so the pragmas below hold for every later read.
	conn.SetMaxOpenConns(1)
	conn.SetConnMaxIdleTime(0)
	q := url.Values{}
	q.Set("query_only", "1")
	q.Set("busy_timeout", "5000")
	for name, v := range q {
		// A damaged file fails here too; mode=ro still holds, so reads report the fault themselves.
		_, _ = conn.ExecContext(context.Background(), "PRAGMA "+name+" = "+v[0])
	}
	return &ReadOnlyCertStore{db: &DB{DB: conn}}, nil
}

// Close releases the database file.
func (s *ReadOnlyCertStore) Close() error { return s.db.DB.Close() }

// GetCertStorageValue returns the value stored at key.
func (s *ReadOnlyCertStore) GetCertStorageValue(ctx context.Context, key string) (*CertStorageValue, error) {
	return s.db.GetCertStorageValue(ctx, key)
}

// ExistsCertStorageValue reports whether key is stored.
func (s *ReadOnlyCertStore) ExistsCertStorageValue(ctx context.Context, key string) (bool, error) {
	return s.db.ExistsCertStorageValue(ctx, key)
}

// ListCertStorageKeys lists the keys under prefix.
func (s *ReadOnlyCertStore) ListCertStorageKeys(ctx context.Context, prefix string, recursive bool) ([]string, error) {
	return s.db.ListCertStorageKeys(ctx, prefix, recursive)
}

// StatCertStorageValue returns key's metadata.
func (s *ReadOnlyCertStore) StatCertStorageValue(ctx context.Context, key string) (*CertStorageKeyInfo, error) {
	return s.db.StatCertStorageValue(ctx, key)
}

// SaveCertStorageValue always fails.
func (s *ReadOnlyCertStore) SaveCertStorageValue(context.Context, string, []byte) error {
	return ErrCertStorageReadOnly
}

// DeleteCertStorageValue always fails.
func (s *ReadOnlyCertStore) DeleteCertStorageValue(context.Context, string) error {
	return ErrCertStorageReadOnly
}

// AcquireCertStorageLock always fails.
func (s *ReadOnlyCertStore) AcquireCertStorageLock(context.Context, string, time.Duration) (bool, error) {
	return false, ErrCertStorageReadOnly
}

// TouchCertStorageLock always fails.
func (s *ReadOnlyCertStore) TouchCertStorageLock(context.Context, string) error {
	return ErrCertStorageReadOnly
}

// ReleaseCertStorageLock always fails.
func (s *ReadOnlyCertStore) ReleaseCertStorageLock(context.Context, string) error {
	return ErrCertStorageReadOnly
}
