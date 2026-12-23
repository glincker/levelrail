package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrNASSNMPHostNotFound is returned when no SNMP monitoring exists for a host.
var ErrNASSNMPHostNotFound = errors.New("store: nas snmp host not found")

// NASSNMPSecretsKey is the internal/secrets serviceName holding a host's SNMPv3 passwords.
func NASSNMPSecretsKey(host string) string { return "nas-snmp/" + host }

// NASSNMPHost is one NAS's SNMPv3 settings. No password fields.
type NASSNMPHost struct {
	Host              string
	Port              int
	Username          string
	AuthProtocol      string
	PrivProtocol      string
	TimeoutSeconds    int
	Retries           int
	DiskTempWarnC     int
	DiskTempCritC     int
	VolumeWarnPercent int
	VolumeCritPercent int
	CreatedAt         string
	UpdatedAt         string
}

const nasSNMPColumns = `host, port, username, auth_protocol, priv_protocol, timeout_seconds, retries,
	disk_temp_warn_c, disk_temp_crit_c, volume_warn_percent, volume_crit_percent, created_at, updated_at`

func scanNASSNMPHost(scan func(...any) error) (NASSNMPHost, error) {
	var h NASSNMPHost
	err := scan(&h.Host, &h.Port, &h.Username, &h.AuthProtocol, &h.PrivProtocol, &h.TimeoutSeconds, &h.Retries,
		&h.DiskTempWarnC, &h.DiskTempCritC, &h.VolumeWarnPercent, &h.VolumeCritPercent, &h.CreatedAt, &h.UpdatedAt)
	return h, err
}

// SaveNASSNMPHost inserts or replaces a host's settings, keeping its created_at.
func (db *DB) SaveNASSNMPHost(ctx context.Context, h NASSNMPHost) error {
	_, err := db.ExecContext(ctx, `INSERT INTO nas_snmp_hosts (`+nasSNMPColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(host) DO UPDATE SET port=excluded.port, username=excluded.username, auth_protocol=excluded.auth_protocol,
		priv_protocol=excluded.priv_protocol, timeout_seconds=excluded.timeout_seconds, retries=excluded.retries,
		disk_temp_warn_c=excluded.disk_temp_warn_c, disk_temp_crit_c=excluded.disk_temp_crit_c,
		volume_warn_percent=excluded.volume_warn_percent, volume_crit_percent=excluded.volume_crit_percent, updated_at=excluded.updated_at`,
		h.Host, h.Port, h.Username, h.AuthProtocol, h.PrivProtocol, h.TimeoutSeconds, h.Retries,
		h.DiskTempWarnC, h.DiskTempCritC, h.VolumeWarnPercent, h.VolumeCritPercent, h.CreatedAt, h.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: save nas snmp host: %w", err)
	}
	return nil
}

// GetNASSNMPHost returns one host's settings.
func (db *DB) GetNASSNMPHost(ctx context.Context, host string) (NASSNMPHost, error) {
	h, err := scanNASSNMPHost(db.QueryRowContext(ctx, `SELECT `+nasSNMPColumns+` FROM nas_snmp_hosts WHERE host = ?`, host).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return NASSNMPHost{}, ErrNASSNMPHostNotFound
	}
	if err != nil {
		return NASSNMPHost{}, fmt.Errorf("store: get nas snmp host: %w", err)
	}
	return h, nil
}

// ListNASSNMPHosts returns every monitored host.
func (db *DB) ListNASSNMPHosts(ctx context.Context) ([]NASSNMPHost, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+nasSNMPColumns+` FROM nas_snmp_hosts ORDER BY host`)
	if err != nil {
		return nil, fmt.Errorf("store: list nas snmp hosts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []NASSNMPHost{}
	for rows.Next() {
		h, err := scanNASSNMPHost(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan nas snmp host: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list nas snmp hosts: %w", err)
	}
	return out, nil
}

// DeleteNASSNMPHost removes a host's settings, history and alert state.
func (db *DB) DeleteNASSNMPHost(ctx context.Context, host string) error {
	for _, q := range []string{`DELETE FROM nas_health_history WHERE host = ?`, `DELETE FROM nas_health_state WHERE host = ?`} {
		if _, err := db.ExecContext(ctx, q, host); err != nil {
			return fmt.Errorf("store: delete nas health: %w", err)
		}
	}
	res, err := db.ExecContext(ctx, `DELETE FROM nas_snmp_hosts WHERE host = ?`, host)
	if err != nil {
		return fmt.Errorf("store: delete nas snmp host: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNASSNMPHostNotFound
	}
	return nil
}
