package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

// CertStats sizes the ingress certificate store: issued certificates, the ACME account and OCSP staples.
type CertStats struct {
	Entries int   `json:"entries"`
	Bytes   int64 `json:"bytes"`
	// ACMEAccount is true when an ACME account key is stored, so a rebuilt server need not register again.
	ACMEAccount bool `json:"acme_account"`
}

// internal marker rows under this prefix are bookkeeping, not certificate material.
const certInternalPrefix = "levelrail/"

func certStats(ctx context.Context, q rowQuerier) (CertStats, error) {
	// ref: 28dc04bc6471
	var s CertStats
	var acct int
	// An older snapshot may predate the table; the query then fails and reports an empty store.
	err := q.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(LENGTH(value)), 0),
		COALESCE(MAX(CASE WHEN key LIKE 'acme/%/users/%' THEN 1 ELSE 0 END), 0)
		FROM cert_storage WHERE key NOT LIKE ?`, certInternalPrefix+"%").Scan(&s.Entries, &s.Bytes, &acct)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return CertStats{}, nil
		}
		return CertStats{}, fmt.Errorf("store: cert storage stats: %w", err)
	}
	s.ACMEAccount = acct != 0
	return s, nil
}

// CertStorageStats sizes the live certificate store.
func (db *DB) CertStorageStats(ctx context.Context) (CertStats, error) {
	return certStats(ctx, db)
}

func openSnapshotFile(path string, readOnly bool) (*sql.DB, error) {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	if readOnly {
		u.RawQuery = "mode=ro"
	}
	conn, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("store: open snapshot: %w", err)
	}
	return conn, nil
}

// CertStorageStatsFile sizes the certificate store inside a snapshot file.
func CertStorageStatsFile(ctx context.Context, path string) (CertStats, error) {
	conn, err := openSnapshotFile(path, true)
	if err != nil {
		return CertStats{}, err
	}
	defer func() { _ = conn.Close() }()
	return certStats(ctx, conn)
}

// PrepareCertSnapshot clears issuance locks in a snapshot file so a restored server never waits on a dead holder.
// With dropCerts it also removes every stored certificate and the ACME account.
func PrepareCertSnapshot(ctx context.Context, path string, dropCerts bool) error {
	conn, err := openSnapshotFile(path, false)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	stmts := []string{`DELETE FROM cert_storage_locks`}
	if dropCerts {
		stmts = append(stmts, `DELETE FROM cert_storage`)
	}
	for _, q := range stmts {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			if strings.Contains(err.Error(), "no such table") {
				return nil
			}
			return fmt.Errorf("store: prepare cert snapshot: %w", err)
		}
	}
	if dropCerts {
		if _, err := conn.ExecContext(ctx, `VACUUM`); err != nil {
			return fmt.Errorf("store: compact cert snapshot: %w", err)
		}
	}
	return nil
}
