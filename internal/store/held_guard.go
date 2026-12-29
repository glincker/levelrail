package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync/atomic"
)

// ErrHeldStateMoved refuses a released agent action because the state its approval covered changed.
var ErrHeldStateMoved = errors.New("store: not executed, the state changed after it was approved")

// maxGuardAttempts bounds the recheck loop on a busy store; an internal limit, not a tunable.
const maxGuardAttempts = 10

type writeGuardKey struct{}

type writeGuard struct {
	check  func(context.Context) error
	passed atomic.Bool
}

// WithWriteGuard makes the first desired state write under ctx commit only while check passes.
func WithWriteGuard(ctx context.Context, check func(context.Context) error) context.Context {
	// ref: 22a2f7391aaa
	return context.WithValue(ctx, writeGuardKey{}, &writeGuard{check: check})
}

func pendingWriteGuard(ctx context.Context) *writeGuard {
	g, _ := ctx.Value(writeGuardKey{}).(*writeGuard)
	if g == nil || g.passed.Load() {
		return nil
	}
	return g
}

// CheckWriteGuard runs a pending guard early, before a handler's irreversible steps. The write itself still rechecks.
func CheckWriteGuard(ctx context.Context) error {
	g := pendingWriteGuard(ctx)
	if g == nil {
		return nil
	}
	return g.check(context.WithValue(ctx, writeGuardKey{}, (*writeGuard)(nil)))
}

// SpendWriteGuard checks and then disarms a pending guard, for an action whose own first steps change the
// checked state (a cascade, a repoint of published files). Nothing rechecks after it.
func SpendWriteGuard(ctx context.Context) error {
	g := pendingWriteGuard(ctx)
	if g == nil {
		return nil
	}
	if err := CheckWriteGuard(ctx); err != nil {
		return err
	}
	g.passed.Store(true)
	return nil
}

// CarryWriteGuard returns a func that puts ctx's pending guard on a detached context.
func CarryWriteGuard(ctx context.Context) func(context.Context) context.Context {
	g := pendingWriteGuard(ctx)
	return func(to context.Context) context.Context {
		if g == nil {
			return to
		}
		return context.WithValue(to, writeGuardKey{}, g)
	}
}

// changeStamp moves on every row written by this connection or committed by another.
type changeStamp struct{ total, version int64 }

func readChangeStamp(ctx context.Context, query func(context.Context, string, ...any) *sql.Row) (changeStamp, error) {
	var s changeStamp
	if err := query(ctx, `SELECT total_changes()`).Scan(&s.total); err != nil {
		return s, fmt.Errorf("store: read change count: %w", err)
	}
	if err := query(ctx, `PRAGMA data_version`).Scan(&s.version); err != nil {
		return s, fmt.Errorf("store: read data version: %w", err)
	}
	return s, nil
}

// beginGuarded opens a write transaction. With a pending guard, the check runs outside it and the
// transaction is kept only if nothing was written since, so no write fits between check and commit.
// Call passed after a successful commit.
func (db *DB) beginGuarded(ctx context.Context) (tx *sql.Tx, passed func(), err error) {
	g := pendingWriteGuard(ctx)
	if g == nil {
		tx, err = db.BeginTx(ctx, nil)
		return tx, func() {}, err
	}
	for range maxGuardAttempts {
		before, err := readChangeStamp(ctx, db.QueryRowContext)
		if err != nil {
			return nil, nil, err
		}
		if err := g.check(context.WithValue(ctx, writeGuardKey{}, (*writeGuard)(nil))); err != nil {
			return nil, nil, err
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, nil, fmt.Errorf("store: begin guarded write: %w", err)
		}
		now, err := readChangeStamp(ctx, tx.QueryRowContext)
		if err == nil && now == before {
			return tx, func() { g.passed.Store(true) }, nil
		}
		_ = tx.Rollback()
		if err != nil {
			return nil, nil, err
		}
	}
	return nil, nil, fmt.Errorf("%w: it kept changing while being checked", ErrHeldStateMoved)
}

// execGuarded is ExecContext for a single statement that changes desired state.
func (db *DB) execGuarded(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if pendingWriteGuard(ctx) == nil {
		return db.ExecContext(ctx, query, args...)
	}
	tx, passed, err := db.beginGuarded(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	// A statement that matched nothing did not use the approval's one check.
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if n > 0 {
		passed()
	}
	return res, nil
}
