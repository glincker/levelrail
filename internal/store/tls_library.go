package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// TLSLibraryStatusActive marks a library certificate the ingress loads.
const TLSLibraryStatusActive = "active"

// ErrTLSLibraryVersionExists reports a concurrent writer took the version number first.
var ErrTLSLibraryVersionExists = errors.New("store: tls library version already exists")

// TLSLibrarySecretsKey is the secrets service one library certificate version is stored under,
// with the same certificate and private key env keys a per-domain upload uses. The random
// suffix keeps a half-written upload from ever landing on another writer's service.
func TLSLibrarySecretsKey(id string, version int, suffix string) string {
	// ref: 0444a163d8a0
	return TLSLibrarySecretsPrefix(id) + "v" + strconv.Itoa(version) + "-" + suffix
}

// TLSLibrarySecretsPrefix is the prefix every version's secrets service of id starts with.
func TLSLibrarySecretsPrefix(id string) string { return "tls-library/" + id + "/" }

// TLSLibraryCert is one own certificate in the library; Active is its served version.
type TLSLibraryCert struct {
	ID            string
	Name          string
	ActiveVersion int
	Status        string
	CreatedAt     time.Time
	CreatedBy     string
	Active        TLSLibraryVersion
}

// TLSLibraryVersion is the public metadata of one uploaded version. No key material.
type TLSLibraryVersion struct {
	CertID      string
	Version     int
	SANs        []string
	Issuer      string
	NotBefore   time.Time
	NotAfter    time.Time
	Fingerprint string
	CreatedAt   time.Time
	// SecretRef is the secrets service holding this version's chain and key.
	SecretRef string
}

const tlsLibrarySelect = `
	SELECT c.id, c.name, c.active_version, c.status, c.created_at, c.created_by,
	       v.version, v.sans_json, v.issuer, v.not_before, v.not_after, v.fingerprint, v.created_at, v.secret_ref
	FROM tls_library_cert c
	JOIN tls_library_version v ON v.cert_id = c.id AND v.version = c.active_version`

// CreateTLSLibraryCert inserts a certificate and its first version in one transaction.
func (db *DB) CreateTLSLibraryCert(ctx context.Context, c TLSLibraryCert, v TLSLibraryVersion) error {
	defer db.noteChange(ChangeCertificates)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: create tls library cert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if c.Status == "" {
		c.Status = TLSLibraryStatusActive
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tls_library_cert (id, name, active_version, status, created_at, created_by) VALUES (?, ?, ?, ?, ?, ?)
	`, c.ID, c.Name, v.Version, c.Status, formatTLSLibTime(c.CreatedAt), c.CreatedBy); err != nil {
		return fmt.Errorf("store: create tls library cert: %w", err)
	}
	v.CertID = c.ID
	if err := insertTLSLibraryVersion(ctx, tx, v); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: create tls library cert: commit: %w", err)
	}
	return nil
}

// AddTLSLibraryVersion records a new version and makes it active.
func (db *DB) AddTLSLibraryVersion(ctx context.Context, v TLSLibraryVersion) error {
	defer db.noteChange(ChangeCertificates)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: add tls library version: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tls_library_version WHERE cert_id = ? AND version = ?`, v.CertID, v.Version).Scan(&n); err != nil {
		return fmt.Errorf("store: add tls library version: %w", err)
	}
	if n > 0 {
		return ErrTLSLibraryVersionExists
	}
	if err := insertTLSLibraryVersion(ctx, tx, v); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tls_library_cert SET active_version = ? WHERE id = ?`, v.Version, v.CertID); err != nil {
		return fmt.Errorf("store: add tls library version: activate: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: add tls library version: commit: %w", err)
	}
	return nil
}

func insertTLSLibraryVersion(ctx context.Context, tx *sql.Tx, v TLSLibraryVersion) error {
	sans, err := json.Marshal(v.SANs)
	if err != nil {
		return fmt.Errorf("store: encode tls library sans: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tls_library_version (cert_id, version, sans_json, issuer, not_before, not_after, fingerprint, created_at, secret_ref)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, v.CertID, v.Version, string(sans), v.Issuer, formatTLSLibTime(v.NotBefore), formatTLSLibTime(v.NotAfter), v.Fingerprint, formatTLSLibTime(v.CreatedAt), v.SecretRef); err != nil {
		return fmt.Errorf("store: insert tls library version: %w", err)
	}
	return nil
}

// SetTLSLibraryActiveVersion switches the served version; the version must exist.
func (db *DB) SetTLSLibraryActiveVersion(ctx context.Context, id string, version int) error {
	defer db.noteChange(ChangeCertificates)
	res, err := db.ExecContext(ctx, `
		UPDATE tls_library_cert SET active_version = ?
		WHERE id = ? AND EXISTS (SELECT 1 FROM tls_library_version WHERE cert_id = ? AND version = ?)
	`, version, id, id, version)
	if err != nil {
		return fmt.Errorf("store: set tls library active version: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// GetTLSLibraryCert returns one certificate with its active version.
func (db *DB) GetTLSLibraryCert(ctx context.Context, id string) (TLSLibraryCert, bool, error) {
	rows, err := db.QueryContext(ctx, tlsLibrarySelect+` WHERE c.id = ?`, id)
	if err != nil {
		return TLSLibraryCert{}, false, fmt.Errorf("store: get tls library cert: %w", err)
	}
	out, err := scanTLSLibraryCerts(rows)
	if err != nil || len(out) == 0 {
		return TLSLibraryCert{}, false, err
	}
	return out[0], true, nil
}

// ListTLSLibraryCerts returns every library certificate with its active version, by name.
func (db *DB) ListTLSLibraryCerts(ctx context.Context) ([]TLSLibraryCert, error) {
	rows, err := db.reader().QueryContext(ctx, tlsLibrarySelect+` ORDER BY c.name, c.id`)
	if err != nil {
		return nil, fmt.Errorf("store: list tls library certs: %w", err)
	}
	return scanTLSLibraryCerts(rows)
}

func scanTLSLibraryCerts(rows *sql.Rows) ([]TLSLibraryCert, error) {
	defer func() { _ = rows.Close() }()
	var out []TLSLibraryCert
	for rows.Next() {
		var c TLSLibraryCert
		var created, sans, vb, va, vc string
		if err := rows.Scan(&c.ID, &c.Name, &c.ActiveVersion, &c.Status, &created, &c.CreatedBy,
			&c.Active.Version, &sans, &c.Active.Issuer, &vb, &va, &c.Active.Fingerprint, &vc, &c.Active.SecretRef); err != nil {
			return nil, fmt.Errorf("store: scan tls library cert: %w", err)
		}
		c.Active.CertID = c.ID
		if err := json.Unmarshal([]byte(sans), &c.Active.SANs); err != nil {
			return nil, fmt.Errorf("store: decode tls library sans: %w", err)
		}
		var err error
		if c.CreatedAt, err = parseTLSLibTimes(created, vb, va, vc, &c.Active); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate tls library certs: %w", err)
	}
	return out, nil
}

// ListTLSLibraryVersions returns every kept version of a certificate, newest first.
func (db *DB) ListTLSLibraryVersions(ctx context.Context, id string) ([]TLSLibraryVersion, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT version, sans_json, issuer, not_before, not_after, fingerprint, created_at, secret_ref
		FROM tls_library_version WHERE cert_id = ? ORDER BY version DESC
	`, id)
	if err != nil {
		return nil, fmt.Errorf("store: list tls library versions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TLSLibraryVersion
	for rows.Next() {
		v := TLSLibraryVersion{CertID: id}
		var sans, vb, va, vc string
		if err := rows.Scan(&v.Version, &sans, &v.Issuer, &vb, &va, &v.Fingerprint, &vc, &v.SecretRef); err != nil {
			return nil, fmt.Errorf("store: scan tls library version: %w", err)
		}
		if err := json.Unmarshal([]byte(sans), &v.SANs); err != nil {
			return nil, fmt.Errorf("store: decode tls library sans: %w", err)
		}
		if _, err := parseTLSLibTimes(vc, vb, va, vc, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate tls library versions: %w", err)
	}
	return out, nil
}

// PrunableTLSLibraryVersions returns the versions past the newest keep, never the
// active one, so the caller can erase each secret before deleting its row.
func (db *DB) PrunableTLSLibraryVersions(ctx context.Context, id string, keep int) ([]TLSLibraryVersion, error) {
	c, found, err := db.GetTLSLibraryCert(ctx, id)
	if err != nil || !found {
		return nil, err
	}
	versions, err := db.ListTLSLibraryVersions(ctx, id)
	if err != nil {
		return nil, err
	}
	var out []TLSLibraryVersion
	for i, v := range versions {
		if i >= keep && v.Version != c.ActiveVersion {
			out = append(out, v)
		}
	}
	return out, nil
}

// DeleteTLSLibraryVersion removes one inactive version row.
func (db *DB) DeleteTLSLibraryVersion(ctx context.Context, id string, version int) error {
	if _, err := db.ExecContext(ctx, `
		DELETE FROM tls_library_version WHERE cert_id = ? AND version = ?
		AND version <> (SELECT active_version FROM tls_library_cert WHERE id = ?)
	`, id, version, id); err != nil {
		return fmt.Errorf("store: delete tls library version: %w", err)
	}
	return nil
}

// ListSecretServicesWithPrefix names every secrets service starting with prefix,
// so a removal can sweep versions no row points at any more.
func (db *DB) ListSecretServicesWithPrefix(ctx context.Context, prefix string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT service_name FROM service_secrets WHERE substr(service_name, 1, ?) = ?
		UNION SELECT service_name FROM service_secret_values WHERE substr(service_name, 1, ?) = ?
		ORDER BY 1
	`, len(prefix), prefix, len(prefix), prefix)
	if err != nil {
		return nil, fmt.Errorf("store: list secret services by prefix: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: scan secret service: %w", err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// DeleteTLSLibraryCert removes a certificate and every version row. Idempotent.
func (db *DB) DeleteTLSLibraryCert(ctx context.Context, id string) error {
	defer db.noteChange(ChangeCertificates)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete tls library cert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM tls_library_version WHERE cert_id = ?`, id); err != nil {
		return fmt.Errorf("store: delete tls library versions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tls_library_cert WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete tls library cert: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete tls library cert: commit: %w", err)
	}
	return nil
}

func formatTLSLibTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// parseTLSLibTimes fills v's times and returns the parsed first value.
func parseTLSLibTimes(first, notBefore, notAfter, created string, v *TLSLibraryVersion) (time.Time, error) {
	var out [4]time.Time
	for i, s := range []string{first, notBefore, notAfter, created} {
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return time.Time{}, fmt.Errorf("store: parse tls library time: %w", err)
		}
		out[i] = t
	}
	v.NotBefore, v.NotAfter, v.CreatedAt = out[1], out[2], out[3]
	return out[0], nil
}
