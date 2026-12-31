package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// DomainClientCert requires visitors of Domain to present a certificate
// signed by a CA in CAPEM.
type DomainClientCert struct {
	Domain string
	CAPEM  string
}

// GetDomainClientCert returns domain's requirement, found false when none is set.
func (db *DB) GetDomainClientCert(ctx context.Context, domain string) (DomainClientCert, bool, error) {
	// ref: b6a94eb949ed
	c := DomainClientCert{Domain: domain}
	err := db.QueryRowContext(ctx, `SELECT ca_pem FROM domain_client_certs WHERE domain = ?`, domain).Scan(&c.CAPEM)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return DomainClientCert{}, false, fmt.Errorf("store: get domain client cert: %w", err)
	}
	return c, true, nil
}

// SetDomainClientCert upserts domain's requirement.
func (db *DB) SetDomainClientCert(ctx context.Context, domain, caPEM string) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO domain_client_certs (domain, ca_pem) VALUES (?, ?)
		ON CONFLICT (domain) DO UPDATE SET ca_pem = excluded.ca_pem
	`, domain, caPEM)
	if err != nil {
		return fmt.Errorf("store: set domain client cert: %w", err)
	}
	return nil
}

// DeleteDomainClientCert removes domain's requirement, if any.
func (db *DB) DeleteDomainClientCert(ctx context.Context, domain string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM domain_client_certs WHERE domain = ?`, domain); err != nil {
		return fmt.Errorf("store: delete domain client cert: %w", err)
	}
	return nil
}

// ListDomainClientCerts returns every requirement, ordered by domain.
func (db *DB) ListDomainClientCerts(ctx context.Context) ([]DomainClientCert, error) {
	rows, err := db.QueryContext(ctx, `SELECT domain, ca_pem FROM domain_client_certs ORDER BY domain`)
	if err != nil {
		return nil, fmt.Errorf("store: list domain client certs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DomainClientCert
	for rows.Next() {
		var c DomainClientCert
		if err := rows.Scan(&c.Domain, &c.CAPEM); err != nil {
			return nil, fmt.Errorf("store: scan domain client cert: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list domain client certs: %w", err)
	}
	return out, nil
}
