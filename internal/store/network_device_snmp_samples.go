package store

import (
	"context"
	"fmt"
	"slices"
)

// NetworkDeviceSNMPSample is the lowest supply and highest temperature of one reading, -1 when absent.
type NetworkDeviceSNMPSample struct {
	At            string
	SupplyPercent int
	TempCelsius   int
}

// AddNetworkDeviceSNMPSample stores a reading and keeps the newest keep of the device.
func (db *DB) AddNetworkDeviceSNMPSample(ctx context.Context, deviceID string, s NetworkDeviceSNMPSample, keep int) error {
	// ref: 4c618b2ae5e5
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO network_device_snmp_samples (device_id, at, supply_percent, temp_celsius) VALUES (?,?,?,?)`,
		deviceID, s.At, s.SupplyPercent, s.TempCelsius); err != nil {
		return fmt.Errorf("store: add snmp sample: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM network_device_snmp_samples WHERE device_id = ? AND at NOT IN
		(SELECT at FROM network_device_snmp_samples WHERE device_id = ? ORDER BY at DESC LIMIT ?)`, deviceID, deviceID, keep); err != nil {
		return fmt.Errorf("store: prune snmp samples: %w", err)
	}
	return nil
}

// ListNetworkDeviceSNMPSamples returns up to limit readings, oldest first.
func (db *DB) ListNetworkDeviceSNMPSamples(ctx context.Context, deviceID string, limit int) ([]NetworkDeviceSNMPSample, error) {
	rows, err := db.QueryContext(ctx, `SELECT at, supply_percent, temp_celsius FROM network_device_snmp_samples WHERE device_id = ? ORDER BY at DESC LIMIT ?`, deviceID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list snmp samples: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []NetworkDeviceSNMPSample{}
	for rows.Next() {
		var s NetworkDeviceSNMPSample
		if err := rows.Scan(&s.At, &s.SupplyPercent, &s.TempCelsius); err != nil {
			return nil, fmt.Errorf("store: scan snmp sample: %w", err)
		}
		out = append(out, s)
	}
	slices.Reverse(out)
	return out, rows.Err()
}
