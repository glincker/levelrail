package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// EnvironmentDefaults is what an environment hands to apps created in it
// without their own values.
type EnvironmentDefaults struct {
	EnvironmentID      string
	MemoryBytes        int64
	NanoCPUs           int64
	RequestMemoryBytes int64
	RequestNanoCPUs    int64
}

// IsZero reports whether the row would change nothing.
func (d EnvironmentDefaults) IsZero() bool {
	return d.MemoryBytes == 0 && d.NanoCPUs == 0 && d.RequestMemoryBytes == 0 &&
		d.RequestNanoCPUs == 0
}

// ApplyTo fills the resource fields res leaves unset; explicit values always
// win. It returns the same pointer when res is non-nil, a new value otherwise.
func (d EnvironmentDefaults) ApplyTo(res *ServiceResources) *ServiceResources {
	if d.MemoryBytes == 0 && d.NanoCPUs == 0 && d.RequestMemoryBytes == 0 && d.RequestNanoCPUs == 0 {
		return res
	}
	out := ServiceResources{}
	if res != nil {
		out = *res
	}
	if out.MemoryBytes == 0 {
		out.MemoryBytes = d.MemoryBytes
	}
	if out.NanoCPUs == 0 {
		out.NanoCPUs = d.NanoCPUs
	}
	if out.RequestMemoryBytes == 0 {
		out.RequestMemoryBytes = d.RequestMemoryBytes
	}
	if out.RequestNanoCPUs == 0 {
		out.RequestNanoCPUs = d.RequestNanoCPUs
	}
	return &out
}

const environmentDefaultsColumns = `environment_id, memory_bytes, nano_cpus, request_memory_bytes, request_nano_cpus`

type defaultsScanner interface{ Scan(dest ...any) error }

func scanEnvironmentDefaults(s defaultsScanner) (EnvironmentDefaults, error) {
	var d EnvironmentDefaults
	if err := s.Scan(&d.EnvironmentID, &d.MemoryBytes, &d.NanoCPUs, &d.RequestMemoryBytes, &d.RequestNanoCPUs); err != nil {
		return EnvironmentDefaults{}, err
	}
	return d, nil
}

// GetEnvironmentDefaults returns the environment's defaults, zero when none are set.
func (db *DB) GetEnvironmentDefaults(ctx context.Context, envID string) (EnvironmentDefaults, error) {
	d, err := scanEnvironmentDefaults(db.QueryRowContext(ctx, `SELECT `+environmentDefaultsColumns+` FROM environment_defaults WHERE environment_id = ?`, envID))
	if errors.Is(err, sql.ErrNoRows) {
		return EnvironmentDefaults{EnvironmentID: envID}, nil
	}
	if err != nil {
		return EnvironmentDefaults{}, fmt.Errorf("store: get environment defaults %q: %w", envID, err)
	}
	return d, nil
}

// SetEnvironmentDefaults replaces the environment's defaults. An all zero
// value removes the row.
func (db *DB) SetEnvironmentDefaults(ctx context.Context, d EnvironmentDefaults) error {
	if d.IsZero() {
		return db.DeleteEnvironmentDefaults(ctx, d.EnvironmentID)
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO environment_defaults (`+environmentDefaultsColumns+`, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(environment_id) DO UPDATE SET
			memory_bytes = excluded.memory_bytes, nano_cpus = excluded.nano_cpus,
			request_memory_bytes = excluded.request_memory_bytes, request_nano_cpus = excluded.request_nano_cpus,
			updated_at = excluded.updated_at`,
		d.EnvironmentID, d.MemoryBytes, d.NanoCPUs, d.RequestMemoryBytes, d.RequestNanoCPUs, formatTime(time.Now()))
	if err != nil {
		return fmt.Errorf("store: set environment defaults %q: %w", d.EnvironmentID, err)
	}
	return nil
}

// DeleteEnvironmentDefaults clears every default of an environment.
func (db *DB) DeleteEnvironmentDefaults(ctx context.Context, envID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM environment_defaults WHERE environment_id = ?`, envID); err != nil {
		return fmt.Errorf("store: delete environment defaults %q: %w", envID, err)
	}
	return nil
}
