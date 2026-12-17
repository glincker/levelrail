package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Certificate request states.
const (
	TLSLibraryRequestPending   = "pending"
	TLSLibraryRequestCompleted = "completed"
	TLSLibraryRequestCancelled = "cancelled"
	TLSLibraryRequestExpired   = "expired"
)

// ErrTLSLibraryRequestNotPending reports a request that was already completed or cancelled.
var ErrTLSLibraryRequestNotPending = errors.New("store: tls library request is not pending")

// TLSLibraryRequest is one signing request sent to a company CA. No key material.
type TLSLibraryRequest struct {
	ID           string
	Name         string
	SANs         []string
	KeyAlgorithm string
	CSRPEM       string
	// SecretRef is the secrets service holding the request's private key.
	SecretRef       string
	Status          string
	CreatedBy       string
	CreatedAt       time.Time
	CompletedCertID string
}

const tlsLibraryRequestSelect = `
	SELECT id, name, sans, key_algorithm, csr_pem, secret_ref, status, created_by, created_at, completed_cert_id
	FROM tls_library_requests`

// CreateTLSLibraryRequest inserts a pending request.
func (db *DB) CreateTLSLibraryRequest(ctx context.Context, r TLSLibraryRequest) error {
	// ref: 624248a5352b
	sans, err := json.Marshal(r.SANs)
	if err != nil {
		return fmt.Errorf("store: encode tls library request sans: %w", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tls_library_requests (id, name, sans, key_algorithm, csr_pem, secret_ref, status, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, r.ID, r.Name, string(sans), r.KeyAlgorithm, r.CSRPEM, r.SecretRef, TLSLibraryRequestPending, r.CreatedBy, formatTLSLibTime(r.CreatedAt)); err != nil {
		return fmt.Errorf("store: create tls library request: %w", err)
	}
	return nil
}

// GetTLSLibraryRequest returns one request, false when there is none.
func (db *DB) GetTLSLibraryRequest(ctx context.Context, id string) (TLSLibraryRequest, bool, error) {
	r, err := scanTLSLibraryRequest(db.QueryRowContext(ctx, tlsLibraryRequestSelect+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return TLSLibraryRequest{}, false, nil
	}
	if err != nil {
		return TLSLibraryRequest{}, false, fmt.Errorf("store: get tls library request: %w", err)
	}
	return r, true, nil
}

// ListTLSLibraryRequests returns every request, newest first.
func (db *DB) ListTLSLibraryRequests(ctx context.Context) ([]TLSLibraryRequest, error) {
	rows, err := db.QueryContext(ctx, tlsLibraryRequestSelect+` ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list tls library requests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TLSLibraryRequest
	for rows.Next() {
		r, err := scanTLSLibraryRequest(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan tls library request: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate tls library requests: %w", err)
	}
	return out, nil
}

func scanTLSLibraryRequest(row interface{ Scan(...any) error }) (TLSLibraryRequest, error) {
	var r TLSLibraryRequest
	var sans, created string
	if err := row.Scan(&r.ID, &r.Name, &sans, &r.KeyAlgorithm, &r.CSRPEM, &r.SecretRef, &r.Status, &r.CreatedBy, &created, &r.CompletedCertID); err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(sans), &r.SANs); err != nil {
		return r, fmt.Errorf("decode sans: %w", err)
	}
	t, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return r, fmt.Errorf("parse time: %w", err)
	}
	r.CreatedAt = t
	return r, nil
}

// ListTLSLibraryRequestsToExpire returns pending and expired requests that still have a key.
// A row that cannot be read is reported in the error and the rest are still returned.
func (db *DB) ListTLSLibraryRequestsToExpire(ctx context.Context) ([]TLSLibraryRequest, error) {
	rows, err := db.QueryContext(ctx, tlsLibraryRequestSelect+` WHERE status IN (?, ?) AND secret_ref <> '' ORDER BY created_at, id`,
		TLSLibraryRequestPending, TLSLibraryRequestExpired)
	if err != nil {
		return nil, fmt.Errorf("store: list tls library requests to expire: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TLSLibraryRequest
	var bad []error
	for rows.Next() {
		r, err := scanTLSLibraryRequest(rows)
		if err != nil {
			bad = append(bad, fmt.Errorf("store: scan tls library request %q: %w", r.ID, err))
			continue
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		bad = append(bad, fmt.Errorf("store: iterate tls library requests: %w", err))
	}
	return out, errors.Join(bad...)
}

// ClearTLSLibraryRequestSecretRef records that a request's key has been erased.
func (db *DB) ClearTLSLibraryRequestSecretRef(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `UPDATE tls_library_requests SET secret_ref = '' WHERE id = ? AND status = ?`,
		id, TLSLibraryRequestExpired); err != nil {
		return fmt.Errorf("store: clear tls library request secret ref: %w", err)
	}
	return nil
}

// CancelTLSLibraryRequest marks a pending request cancelled; any other is refused.
func (db *DB) CancelTLSLibraryRequest(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `UPDATE tls_library_requests SET status = ? WHERE id = ? AND status = ?`,
		TLSLibraryRequestCancelled, id, TLSLibraryRequestPending)
	if err != nil {
		return fmt.Errorf("store: cancel tls library request: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrTLSLibraryRequestNotPending, err)
	}
	return nil
}

// ExpireTLSLibraryRequest marks a still pending request expired.
func (db *DB) ExpireTLSLibraryRequest(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `UPDATE tls_library_requests SET status = ? WHERE id = ? AND status = ?`,
		TLSLibraryRequestExpired, id, TLSLibraryRequestPending)
	if err != nil {
		return fmt.Errorf("store: expire tls library request: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrTLSLibraryRequestNotPending, err)
	}
	return nil
}

// DeleteTLSLibraryRequest removes a cancelled or expired request; any other is refused.
func (db *DB) DeleteTLSLibraryRequest(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM tls_library_requests WHERE id = ? AND status IN (?, ?)`,
		id, TLSLibraryRequestCancelled, TLSLibraryRequestExpired)
	if err != nil {
		return fmt.Errorf("store: delete tls library request: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrTLSLibraryRequestNotPending, err)
	}
	return nil
}

// CompleteTLSLibraryRequest adds the library certificate and closes the request in one
// transaction, so a key in use can never belong to a request that is still cancellable.
func (db *DB) CompleteTLSLibraryRequest(ctx context.Context, id string, c TLSLibraryCert, v TLSLibraryVersion) error {
	defer db.noteChange(ChangeCertificates)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: complete tls library request: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE tls_library_requests SET status = ?, completed_cert_id = ? WHERE id = ? AND status = ?`,
		TLSLibraryRequestCompleted, c.ID, id, TLSLibraryRequestPending)
	if err != nil {
		return fmt.Errorf("store: complete tls library request: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrTLSLibraryRequestNotPending, err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tls_library_cert (id, name, active_version, status, created_at, created_by) VALUES (?, ?, ?, ?, ?, ?)
	`, c.ID, c.Name, v.Version, TLSLibraryStatusActive, formatTLSLibTime(c.CreatedAt), c.CreatedBy); err != nil {
		return fmt.Errorf("store: complete tls library request: add cert: %w", err)
	}
	v.CertID = c.ID
	if err := insertTLSLibraryVersion(ctx, tx, v); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: complete tls library request: commit: %w", err)
	}
	return nil
}
