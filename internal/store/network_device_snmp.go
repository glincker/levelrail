package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrNetworkDeviceSNMPNotFound means a device has no SNMP settings.
var ErrNetworkDeviceSNMPNotFound = errors.New("store: no SNMP settings for this device")

// NetworkDeviceSNMP is one device's non-secret SNMP settings.
type NetworkDeviceSNMP struct {
	DeviceID, Version, Username, AuthProtocol, PrivProtocol string
	Port                                                    int
}

// SaveNetworkDeviceSNMP inserts or replaces a device's settings.
func (db *DB) SaveNetworkDeviceSNMP(ctx context.Context, c NetworkDeviceSNMP) error {
	// ref: f980d4987e67
	if _, err := db.ExecContext(ctx, `INSERT INTO network_device_snmp (device_id, version, port, username, auth_protocol, priv_protocol) VALUES (?,?,?,?,?,?)
		ON CONFLICT(device_id) DO UPDATE SET version=excluded.version, port=excluded.port, username=excluded.username, auth_protocol=excluded.auth_protocol, priv_protocol=excluded.priv_protocol`,
		c.DeviceID, c.Version, c.Port, c.Username, c.AuthProtocol, c.PrivProtocol); err != nil {
		return fmt.Errorf("store: save device snmp: %w", err)
	}
	return nil
}

// GetNetworkDeviceSNMP reads a device's settings.
func (db *DB) GetNetworkDeviceSNMP(ctx context.Context, deviceID string) (NetworkDeviceSNMP, error) {
	c := NetworkDeviceSNMP{DeviceID: deviceID}
	err := db.QueryRowContext(ctx, `SELECT version, port, username, auth_protocol, priv_protocol FROM network_device_snmp WHERE device_id = ?`, deviceID).
		Scan(&c.Version, &c.Port, &c.Username, &c.AuthProtocol, &c.PrivProtocol)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNetworkDeviceSNMPNotFound
	}
	if err != nil {
		return c, fmt.Errorf("store: get device snmp: %w", err)
	}
	return c, nil
}

// DeleteNetworkDeviceSNMP removes a device's settings.
func (db *DB) DeleteNetworkDeviceSNMP(ctx context.Context, deviceID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM network_device_snmp WHERE device_id = ?`, deviceID); err != nil {
		return fmt.Errorf("store: delete device snmp: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM network_device_snmp_samples WHERE device_id = ?`, deviceID); err != nil {
		return fmt.Errorf("store: delete device snmp samples: %w", err)
	}
	return nil
}
