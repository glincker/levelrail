package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Sleep modes: deep removes the containers, nap pauses them and keeps their memory.
const (
	SleepModeDeep = "deep"
	SleepModeNap  = "nap"
)

// Nap states. The pausing and napped prefixes carry the fingerprint of what was paused.
const (
	NapArmed         = "armed"
	NapDrop          = "drop"
	NapPausingPrefix = "pausing:"
	NapNappedPrefix  = "napped:"
)

// SetAppSleepMode picks deep or nap for an app that has a sleep setting. Deep
// also ends a nap in progress, so its memory is freed without waiting for a wake.
func (db *DB) SetAppSleepMode(ctx context.Context, serviceName, mode string, now time.Time) error {
	// ref: 8ae2cde02ae0
	res, err := db.ExecContext(ctx, `UPDATE app_sleep SET sleep_mode = ?, updated_at = ? WHERE service_name = ?`, mode, now.UTC().Format(time.RFC3339), serviceName)
	if err != nil {
		return fmt.Errorf("store: set app sleep mode for %q: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: set app sleep mode for %q: no sleep setting", serviceName)
	}
	if mode == SleepModeNap {
		return nil
	}
	return db.dropNap(ctx, serviceName)
}

// dropNap tells the reconciler to remove, not keep, whatever is napping.
func (db *DB) dropNap(ctx context.Context, serviceName string) error {
	if _, err := db.ExecContext(ctx, `UPDATE app_nap SET state = ? WHERE service_name = ?`, NapDrop, serviceName); err != nil {
		return fmt.Errorf("store: drop nap for %q: %w", serviceName, err)
	}
	return nil
}

// SuspendServiceForNap suspends a service and arms its nap in one step, so no
// reconcile pass can see one without the other.
func (db *DB) SuspendServiceForNap(ctx context.Context, name string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: suspend %q for nap: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE desired_services SET suspended = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, name)
	if err != nil {
		return fmt.Errorf("store: suspend %q for nap: %w", name, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrServiceNotFound
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO app_nap (service_name, state) VALUES (?, ?)
		ON CONFLICT(service_name) DO UPDATE SET state = excluded.state WHERE app_nap.state = ?
	`, name, NapArmed, NapDrop); err != nil {
		return fmt.Errorf("store: arm nap for %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: suspend %q for nap: %w", name, err)
	}
	return db.noteAppChange(ctx, name)
}

// GetNapState returns "" for a service that is not napping.
func (db *DB) GetNapState(ctx context.Context, serviceName string) (string, error) {
	var state string
	err := db.QueryRowContext(ctx, `SELECT state FROM app_nap WHERE service_name = ?`, serviceName).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: get nap state for %q: %w", serviceName, err)
	}
	return state, nil
}

// SwapNapState moves from one state to another ("" removes it) and reports
// false when something else changed it first, such as a hand stop.
func (db *DB) SwapNapState(ctx context.Context, serviceName, from, to string) (bool, error) {
	query, args := `UPDATE app_nap SET state = ? WHERE service_name = ? AND state = ?`, []any{to, serviceName, from}
	if to == "" {
		query, args = `DELETE FROM app_nap WHERE service_name = ? AND state = ?`, []any{serviceName, from}
	}
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("store: set nap state for %q: %w", serviceName, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: set nap state for %q: %w", serviceName, err)
	}
	return n > 0, nil
}
