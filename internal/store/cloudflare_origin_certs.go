package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrCloudflareOriginCertNotFound means no Levelrail issued origin certificate has that id.
var ErrCloudflareOriginCertNotFound = errors.New("store: cloudflare origin certificate not found")

// CloudflareOriginCert is one origin certificate Levelrail issued. It holds no key material.
type CloudflareOriginCert struct {
	ID            string
	OrgID         string
	ZoneID        string
	Zone          string
	CFID          string
	Hosts         []string
	KeyType       string
	ExpiresAt     time.Time
	InstallApp    string
	InstallDomain string
	CreatedBy     string
	CreatedAt     time.Time
}

const cloudflareOriginCertCols = `id, org_id, zone_id, zone, cf_id, hosts, key_type, expires_at, install_app, install_domain, created_by, created_at`

// CreateCloudflareOriginCert records a freshly issued certificate.
func (db *DB) CreateCloudflareOriginCert(ctx context.Context, c CloudflareOriginCert) error {
	// ref: 6a34c2091582
	hosts, err := json.Marshal(c.Hosts)
	if err != nil {
		return fmt.Errorf("store: create cloudflare origin cert: %w", err)
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	_, err = db.ExecContext(ctx, `INSERT INTO cloudflare_origin_certs (`+cloudflareOriginCertCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.OrgID, c.ZoneID, c.Zone, c.CFID, string(hosts), c.KeyType, formatTime(c.ExpiresAt), c.InstallApp, c.InstallDomain, c.CreatedBy, formatTime(c.CreatedAt))
	if err != nil {
		return fmt.Errorf("store: create cloudflare origin cert: %w", err)
	}
	return nil
}

// GetCloudflareOriginCert loads one certificate of the org.
func (db *DB) GetCloudflareOriginCert(ctx context.Context, orgID, id string) (CloudflareOriginCert, error) {
	c, err := scanCloudflareOriginCert(db.QueryRowContext(ctx, `SELECT `+cloudflareOriginCertCols+` FROM cloudflare_origin_certs WHERE org_id = ? AND id = ?`, orgID, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return CloudflareOriginCert{}, ErrCloudflareOriginCertNotFound
	}
	return c, err
}

// ListCloudflareOriginCerts returns the org's certificates, newest first; zoneID narrows to one zone.
func (db *DB) ListCloudflareOriginCerts(ctx context.Context, orgID, zoneID string) ([]CloudflareOriginCert, error) {
	q := `SELECT ` + cloudflareOriginCertCols + ` FROM cloudflare_origin_certs WHERE org_id = ?`
	args := []any{orgID}
	if zoneID != "" {
		q += ` AND zone_id = ?`
		args = append(args, zoneID)
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY created_at DESC, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list cloudflare origin certs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []CloudflareOriginCert
	for rows.Next() {
		c, err := scanCloudflareOriginCert(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list cloudflare origin certs: %w", err)
	}
	return out, nil
}

// DeleteCloudflareOriginCert removes the record; a missing id is not an error.
func (db *DB) DeleteCloudflareOriginCert(ctx context.Context, orgID, id string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM cloudflare_origin_certs WHERE org_id = ? AND id = ?`, orgID, id); err != nil {
		return fmt.Errorf("store: delete cloudflare origin cert: %w", err)
	}
	return nil
}

func scanCloudflareOriginCert(scan func(...any) error) (CloudflareOriginCert, error) {
	var c CloudflareOriginCert
	var hosts, expires, created string
	if err := scan(&c.ID, &c.OrgID, &c.ZoneID, &c.Zone, &c.CFID, &hosts, &c.KeyType, &expires, &c.InstallApp, &c.InstallDomain, &c.CreatedBy, &created); err != nil {
		return CloudflareOriginCert{}, err
	}
	if err := json.Unmarshal([]byte(hosts), &c.Hosts); err != nil {
		return CloudflareOriginCert{}, fmt.Errorf("store: scan cloudflare origin cert hosts: %w", err)
	}
	var err error
	if c.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires); err != nil {
		return CloudflareOriginCert{}, fmt.Errorf("store: scan cloudflare origin cert expiry: %w", err)
	}
	if c.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return CloudflareOriginCert{}, fmt.Errorf("store: scan cloudflare origin cert created: %w", err)
	}
	return c, nil
}
