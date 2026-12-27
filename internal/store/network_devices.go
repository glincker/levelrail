package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrNetworkDeviceNotFound is returned when no device has the id.
	ErrNetworkDeviceNotFound = errors.New("store: network device not found")
	// ErrNetworkDeviceExists is returned when another device already has the address.
	ErrNetworkDeviceExists = errors.New("store: network device address already added")
)

// Network device reachability states.
const (
	NetworkDeviceUnknown = "unknown"
	NetworkDeviceOnline  = "online"
	NetworkDeviceOffline = "offline"
)

// NetworkDevice is one piece of network gear and its last check.
type NetworkDevice struct {
	ID            string
	Name          string
	Address       string
	Kind          string
	AdminURL      string
	Status        string
	LastCheckedAt string
	LastOnlineAt  string
	CreatedAt     string
	UpdatedAt     string
	// The certificate the last check saw, all empty when the device serves no TLS.
	CertExpiresAt   string
	CertSubject     string
	CertIssuer      string
	CertFingerprint string
}

const networkDeviceColumns = `id, name, address, kind, admin_url, status, last_checked_at, last_online_at, created_at, updated_at, cert_expires_at, cert_subject, cert_issuer, cert_fingerprint`

func scanNetworkDevice(scan func(...any) error) (NetworkDevice, error) {
	var d NetworkDevice
	err := scan(&d.ID, &d.Name, &d.Address, &d.Kind, &d.AdminURL, &d.Status, &d.LastCheckedAt, &d.LastOnlineAt, &d.CreatedAt, &d.UpdatedAt,
		&d.CertExpiresAt, &d.CertSubject, &d.CertIssuer, &d.CertFingerprint)
	return d, err
}

func networkDeviceWriteErr(op string, err error) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed: network_devices.address") {
		return ErrNetworkDeviceExists
	}
	return fmt.Errorf("store: %s network device: %w", op, err)
}

// CreateNetworkDevice inserts a device.
func (db *DB) CreateNetworkDevice(ctx context.Context, d NetworkDevice) error {
	_, err := db.ExecContext(ctx, `INSERT INTO network_devices (`+networkDeviceColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		d.ID, d.Name, d.Address, d.Kind, d.AdminURL, d.Status, d.LastCheckedAt, d.LastOnlineAt, d.CreatedAt, d.UpdatedAt,
		d.CertExpiresAt, d.CertSubject, d.CertIssuer, d.CertFingerprint)
	if err != nil {
		return networkDeviceWriteErr("create", err)
	}
	return nil
}

// UpdateNetworkDevice replaces what the operator set and the check state.
func (db *DB) UpdateNetworkDevice(ctx context.Context, d NetworkDevice) error {
	res, err := db.ExecContext(ctx, `UPDATE network_devices SET name=?, address=?, kind=?, admin_url=?, status=?, last_checked_at=?, last_online_at=?, updated_at=?, cert_expires_at=?, cert_subject=?, cert_issuer=?, cert_fingerprint=? WHERE id=?`,
		d.Name, d.Address, d.Kind, d.AdminURL, d.Status, d.LastCheckedAt, d.LastOnlineAt, d.UpdatedAt,
		d.CertExpiresAt, d.CertSubject, d.CertIssuer, d.CertFingerprint, d.ID)
	if err != nil {
		return networkDeviceWriteErr("update", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNetworkDeviceNotFound
	}
	return nil
}

// SetNetworkDeviceStatus records a check. A device edited or removed since the check started is left alone.
func (db *DB) SetNetworkDeviceStatus(ctx context.Context, d NetworkDevice) error {
	_, err := db.ExecContext(ctx, `UPDATE network_devices SET status=?, last_checked_at=?, last_online_at=?, cert_expires_at=?, cert_subject=?, cert_issuer=?, cert_fingerprint=? WHERE id=? AND updated_at=?`,
		d.Status, d.LastCheckedAt, d.LastOnlineAt, d.CertExpiresAt, d.CertSubject, d.CertIssuer, d.CertFingerprint, d.ID, d.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: set network device status: %w", err)
	}
	return nil
}

// GetNetworkDevice returns one device.
func (db *DB) GetNetworkDevice(ctx context.Context, id string) (NetworkDevice, error) {
	d, err := scanNetworkDevice(db.QueryRowContext(ctx, `SELECT `+networkDeviceColumns+` FROM network_devices WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return NetworkDevice{}, ErrNetworkDeviceNotFound
	}
	if err != nil {
		return NetworkDevice{}, fmt.Errorf("store: get network device: %w", err)
	}
	return d, nil
}

// ListNetworkDevices returns every device by name.
func (db *DB) ListNetworkDevices(ctx context.Context) ([]NetworkDevice, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+networkDeviceColumns+` FROM network_devices ORDER BY name, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list network devices: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []NetworkDevice{}
	for rows.Next() {
		d, err := scanNetworkDevice(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan network device: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list network devices: %w", err)
	}
	return out, nil
}

// DeleteNetworkDevice removes a device.
func (db *DB) DeleteNetworkDevice(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM network_devices WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete network device: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNetworkDeviceNotFound
	}
	return nil
}
