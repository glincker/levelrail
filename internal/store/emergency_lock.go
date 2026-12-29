package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// EmergencyLock is the persisted instance-wide lock that freezes deploys.
type EmergencyLock struct {
	Locked   bool
	Reason   string
	LockedBy string
	LockedAt time.Time
}

// EmergencyLockState returns the lock; the zero value means unlocked.
func (db *DB) EmergencyLockState(ctx context.Context) (EmergencyLock, error) {
	var l EmergencyLock
	var locked int
	var at string
	err := db.reader().QueryRowContext(ctx, `SELECT locked, reason, locked_by, locked_at FROM emergency_lock WHERE id = 1`).
		Scan(&locked, &l.Reason, &l.LockedBy, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return EmergencyLock{}, nil
	}
	if err != nil {
		return EmergencyLock{}, fmt.Errorf("store: read emergency lock: %w", err)
	}
	l.Locked = locked == 1
	l.LockedAt, _ = time.Parse(time.RFC3339, at)
	return l, nil
}

// SetEmergencyLock turns the lock on. Locking twice keeps the first reason and actor.
func (db *DB) SetEmergencyLock(ctx context.Context, by, reason string, now time.Time) error {
	err := db.execAndExpireApprovedSignIns(ctx, `
		INSERT INTO emergency_lock (id, locked, reason, locked_by, locked_at) VALUES (1, 1, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET locked = 1,
			reason = CASE WHEN emergency_lock.locked = 1 THEN emergency_lock.reason ELSE excluded.reason END,
			locked_by = CASE WHEN emergency_lock.locked = 1 THEN emergency_lock.locked_by ELSE excluded.locked_by END,
			locked_at = CASE WHEN emergency_lock.locked = 1 THEN emergency_lock.locked_at ELSE excluded.locked_at END`,
		reason, by, now.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: set emergency lock: %w", err)
	}
	return nil
}

// ClearEmergencyLock lifts the lock and reports whether one was active. Nothing else is touched.
func (db *DB) ClearEmergencyLock(ctx context.Context, by string, now time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE emergency_lock SET locked = 0, unlock_by = ?, unlock_at = ? WHERE id = 1 AND locked = 1`,
		by, now.UTC().Format(time.RFC3339))
	if err != nil {
		return false, fmt.Errorf("store: clear emergency lock: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
