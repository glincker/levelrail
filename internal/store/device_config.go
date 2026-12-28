package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Device config source errors.
var (
	ErrDeviceConfigNotFound = errors.New("store: device config source not found")
	ErrDeviceConfigExists   = errors.New("store: a device config source with this name exists")
)

// DeviceConfigSource is one router or switch whose configuration is exported on a schedule.
type DeviceConfigSource struct {
	ID, Name, Kind, Address, Username string
	// Fingerprint pins the SSH host key or TLS certificate.
	Fingerprint             string
	IntervalHours, Retain   int
	LastRunAt, LastError    string
	LastChangeAt, CreatedAt string
	ChangeUnread            bool
}

// DeviceConfigVersion is one distinct export; its content is an encrypted secret.
type DeviceConfigVersion struct {
	ID, SourceID, SHA256 string
	SizeBytes            int64
	CreatedAt            string
}

const deviceConfigColumns = `id, name, kind, address, username, fingerprint, interval_hours, retain, last_run_at, last_error, last_change_at, change_unread, created_at`

// CreateDeviceConfigSource inserts a source.
func (db *DB) CreateDeviceConfigSource(ctx context.Context, s DeviceConfigSource) error {
	// ref: 27a782a2541b
	_, err := db.ExecContext(ctx, `INSERT INTO device_config_sources (`+deviceConfigColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		s.ID, s.Name, s.Kind, s.Address, s.Username, s.Fingerprint, s.IntervalHours, s.Retain, s.LastRunAt, s.LastError, s.LastChangeAt, s.ChangeUnread, s.CreatedAt)
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrDeviceConfigExists
	}
	if err != nil {
		return fmt.Errorf("store: create device config source: %w", err)
	}
	return nil
}

// ListDeviceConfigSources returns every source by name.
func (db *DB) ListDeviceConfigSources(ctx context.Context) ([]DeviceConfigSource, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+deviceConfigColumns+` FROM device_config_sources ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list device config sources: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err is checked
	var out []DeviceConfigSource
	for rows.Next() {
		s, err := scanDeviceConfigSource(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan device config source: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list device config sources: %w", err)
	}
	return out, nil
}

// GetDeviceConfigSource loads one source.
func (db *DB) GetDeviceConfigSource(ctx context.Context, id string) (DeviceConfigSource, error) {
	s, err := scanDeviceConfigSource(db.QueryRowContext(ctx, `SELECT `+deviceConfigColumns+` FROM device_config_sources WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrDeviceConfigNotFound
	}
	if err != nil {
		return s, fmt.Errorf("store: get device config source: %w", err)
	}
	return s, nil
}

func scanDeviceConfigSource(scan func(...any) error) (DeviceConfigSource, error) {
	var s DeviceConfigSource
	err := scan(&s.ID, &s.Name, &s.Kind, &s.Address, &s.Username, &s.Fingerprint, &s.IntervalHours, &s.Retain,
		&s.LastRunAt, &s.LastError, &s.LastChangeAt, &s.ChangeUnread, &s.CreatedAt)
	return s, err
}

// SetDeviceConfigRun records the outcome of an export; changedAt is empty when nothing changed.
func (db *DB) SetDeviceConfigRun(ctx context.Context, id, ranAt, lastError, changedAt string, unread bool) error {
	_, err := db.ExecContext(ctx, `UPDATE device_config_sources SET last_run_at = ?, last_error = ?,
		last_change_at = CASE WHEN ? = '' THEN last_change_at ELSE ? END,
		change_unread = CASE WHEN ? THEN 1 ELSE change_unread END WHERE id = ?`, ranAt, lastError, changedAt, changedAt, unread, id)
	if err != nil {
		return fmt.Errorf("store: record device config run: %w", err)
	}
	return nil
}

// AckDeviceConfigChange clears the unread change mark.
func (db *DB) AckDeviceConfigChange(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `UPDATE device_config_sources SET change_unread = 0 WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: acknowledge device config change: %w", err)
	}
	return nil
}

// DeleteDeviceConfigSource removes a source and its version rows.
func (db *DB) DeleteDeviceConfigSource(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM device_config_versions WHERE source_id = ?`, id); err != nil {
		return fmt.Errorf("store: delete device config versions: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM device_config_sources WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete device config source: %w", err)
	}
	return nil
}

// AddDeviceConfigVersion records a distinct export.
func (db *DB) AddDeviceConfigVersion(ctx context.Context, v DeviceConfigVersion) error {
	_, err := db.ExecContext(ctx, `INSERT INTO device_config_versions (id, source_id, sha256, size_bytes, created_at) VALUES (?,?,?,?,?)`,
		v.ID, v.SourceID, v.SHA256, v.SizeBytes, v.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: add device config version: %w", err)
	}
	return nil
}

// ListDeviceConfigVersions returns the versions of a source, newest first.
func (db *DB) ListDeviceConfigVersions(ctx context.Context, sourceID string) ([]DeviceConfigVersion, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, source_id, sha256, size_bytes, created_at FROM device_config_versions
		WHERE source_id = ? ORDER BY created_at DESC, rowid DESC`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("store: list device config versions: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err is checked
	var out []DeviceConfigVersion
	for rows.Next() {
		var v DeviceConfigVersion
		if err := rows.Scan(&v.ID, &v.SourceID, &v.SHA256, &v.SizeBytes, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan device config version: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list device config versions: %w", err)
	}
	return out, nil
}

// DeleteDeviceConfigVersion removes one version row.
func (db *DB) DeleteDeviceConfigVersion(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM device_config_versions WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete device config version: %w", err)
	}
	return nil
}

// UpdateDeviceConfigSource replaces what the operator set.
func (db *DB) UpdateDeviceConfigSource(ctx context.Context, s DeviceConfigSource) error {
	_, err := db.ExecContext(ctx, `UPDATE device_config_sources SET name = ?, address = ?, username = ?, fingerprint = ?, interval_hours = ?, retain = ? WHERE id = ?`,
		s.Name, s.Address, s.Username, s.Fingerprint, s.IntervalHours, s.Retain, s.ID)
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrDeviceConfigExists
	}
	if err != nil {
		return fmt.Errorf("store: update device config source: %w", err)
	}
	return nil
}
