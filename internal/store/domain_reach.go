package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// DomainReach is one domain's reach override and last detection; empty modes mean none.
type DomainReach struct {
	Domain     string
	Override   string
	Detected   string
	Reason     string
	DetectedAt time.Time
}

const domainReachColumns = `domain, override_mode, detected_mode, reason, detected_at`

func scanDomainReach(row interface{ Scan(...any) error }) (DomainReach, error) {
	// ref: 74a8409e84aa
	var r DomainReach
	var at string
	err := row.Scan(&r.Domain, &r.Override, &r.Detected, &r.Reason, &at)
	r.DetectedAt, _ = time.Parse(time.RFC3339, at)
	return r, err
}

// ListDomainReach returns every stored reach row.
func (db *DB) ListDomainReach(ctx context.Context) ([]DomainReach, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+domainReachColumns+` FROM domain_reach ORDER BY domain`)
	if err != nil {
		return nil, fmt.Errorf("store: list domain reach: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DomainReach
	for rows.Next() {
		r, err := scanDomainReach(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan domain reach: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate domain reach: %w", err)
	}
	return out, nil
}

// GetDomainReach returns domain's row, or a zero row when none is stored.
func (db *DB) GetDomainReach(ctx context.Context, domain string) (DomainReach, error) {
	r, err := scanDomainReach(db.QueryRowContext(ctx, `SELECT `+domainReachColumns+` FROM domain_reach WHERE domain = ?`, domain))
	if errors.Is(err, sql.ErrNoRows) {
		return DomainReach{Domain: domain}, nil
	}
	if err != nil {
		return DomainReach{}, fmt.Errorf("store: read domain reach: %w", err)
	}
	return r, nil
}

// SetDomainReachOverride stores the operator's choice; an empty mode returns
// the domain to detection and forgets the last one.
func (db *DB) SetDomainReachOverride(ctx context.Context, domain, mode string) error {
	var err error
	if mode == "" {
		_, err = db.ExecContext(ctx, `DELETE FROM domain_reach WHERE domain = ?`, domain)
	} else {
		_, err = db.ExecContext(ctx, `INSERT INTO domain_reach (domain, override_mode, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(domain) DO UPDATE SET override_mode = excluded.override_mode, updated_at = excluded.updated_at`,
			domain, mode, time.Now().UTC().Format(time.RFC3339))
	}
	if err != nil {
		return fmt.Errorf("store: set domain reach override: %w", err)
	}
	return nil
}

// SaveDetectedReach records a detection without touching the override.
func (db *DB) SaveDetectedReach(ctx context.Context, domain, mode, reason string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := db.ExecContext(ctx, `INSERT INTO domain_reach (domain, detected_mode, reason, detected_at, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(domain) DO UPDATE SET detected_mode = excluded.detected_mode, reason = excluded.reason,
		detected_at = excluded.detected_at, updated_at = excluded.updated_at`, domain, mode, reason, now, now)
	if err != nil {
		return fmt.Errorf("store: save detected reach: %w", err)
	}
	return nil
}

// ListTunnelReachDomains returns the hosts whose effective mode is tunnel.
func (db *DB) ListTunnelReachDomains(ctx context.Context) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT domain FROM domain_reach
		WHERE override_mode = 'tunnel' OR (override_mode = '' AND detected_mode = 'tunnel') ORDER BY domain`)
	if err != nil {
		return nil, fmt.Errorf("store: list tunnel domains: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, fmt.Errorf("store: scan tunnel domain: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate tunnel domains: %w", err)
	}
	return out, nil
}
