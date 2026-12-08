package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// InstallIsNew reports an install that had no history when install traits were first recorded.
// An unrecorded origin counts as upgraded, the answer that never deletes anything.
func (db *DB) InstallIsNew(ctx context.Context) (bool, error) {
	// ref: 1ba2349c9aef
	var origin string
	err := db.QueryRowContext(ctx, `SELECT value FROM install_traits WHERE name = 'origin'`).Scan(&origin)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: read install origin: %w", err)
	}
	return origin == "new", nil
}

// DecideInstallIsNew is InstallIsNew with one more check on the first call: history kept outside
// this database (hasHistory) also marks the install upgraded. Later calls repeat the recorded answer.
func (db *DB) DecideInstallIsNew(ctx context.Context, hasHistory func(context.Context) (bool, error)) (bool, error) {
	isNew, err := db.InstallIsNew(ctx)
	if err != nil || !isNew {
		return false, err
	}
	var decided bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM install_traits WHERE name = 'origin_decided')`).Scan(&decided); err != nil {
		return false, fmt.Errorf("store: read install origin decision: %w", err)
	}
	if decided {
		return true, nil
	}
	has, err := hasHistory(ctx)
	if err != nil {
		return false, fmt.Errorf("store: decide install origin: %w", err)
	}
	if has {
		if _, err := db.ExecContext(ctx, `UPDATE install_traits SET value = 'upgraded' WHERE name = 'origin'`); err != nil {
			return false, fmt.Errorf("store: record install origin: %w", err)
		}
		return false, nil
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO install_traits (name, value) VALUES ('origin_decided', '1')`); err != nil {
		return false, fmt.Errorf("store: record install origin decision: %w", err)
	}
	return true, nil
}

// SleepStackKeptOff reports an install that already slept apps before stack sleep became the default.
func (db *DB) SleepStackKeptOff(ctx context.Context) (bool, error) {
	var off bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM install_traits WHERE name = 'sleep_stack' AND value = 'off')`).Scan(&off); err != nil {
		return false, fmt.Errorf("store: read sleep stack trait: %w", err)
	}
	return off, nil
}
