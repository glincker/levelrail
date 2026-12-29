package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Kinds of a recorded secret leak.
const (
	SecretLeakKindSecret = "secret"
	SecretLeakKindShape  = "shape"
)

// ErrSecretLeakNotFound means the app has no leak record with that id.
var ErrSecretLeakNotFound = errors.New("store: secret leak not found")

// ErrSecretLeakSeenAgain means the secret was logged after the time it was said to be resolved.
var ErrSecretLeakSeenAgain = errors.New("store: secret leak was seen again")

// SecretLeak is one secret name or key shape seen in one app's logs. It holds no value.
type SecretLeak struct {
	ID, App, Kind, Name              string
	FirstSeen, LastSeen, DismissedAt time.Time
	Count                            int64
}

// RecordSecretLeak adds seen to the app's record and reports whether an alert is due: at most one per window,
// and a dismissed record stays quiet until it is seen again a window after the dismissal. A resolved record reopens at once.
func (db *DB) RecordSecretLeak(ctx context.Context, seen SecretLeak, window time.Duration, now time.Time) (SecretLeak, bool, error) {
	// ref: 12f5ea894eb5
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return SecretLeak{}, false, fmt.Errorf("store: secret leak id: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return SecretLeak{}, false, fmt.Errorf("store: record secret leak: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO secret_leaks (id, app_name, kind, name, first_seen, last_seen, hit_count)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (app_name, kind, name) DO UPDATE SET first_seen = min(first_seen, excluded.first_seen),
			last_seen = max(last_seen, excluded.last_seen), hit_count = hit_count + excluded.hit_count`,
		"sl_"+hex.EncodeToString(raw[:]), seen.App, seen.Kind, seen.Name, seen.FirstSeen.UnixNano(), seen.LastSeen.UnixNano(), seen.Count); err != nil {
		return SecretLeak{}, false, fmt.Errorf("store: record secret leak for %q: %w", seen.App, err)
	}
	// A dismissed record reopens only for output seen after the quiet window. notified_at 0 on a dismissed
	// record marks it resolved: any later hit means the fix did not hold.
	if _, err := tx.ExecContext(ctx, `UPDATE secret_leaks SET dismissed_at = 0, notified_at = 0
		WHERE app_name = ? AND kind = ? AND name = ? AND dismissed_at > 0
			AND (? >= dismissed_at + ? OR (notified_at = 0 AND ? > dismissed_at))`,
		seen.App, seen.Kind, seen.Name, seen.LastSeen.UnixNano(), window.Nanoseconds(), seen.LastSeen.UnixNano()); err != nil {
		return SecretLeak{}, false, fmt.Errorf("store: reopen secret leak for %q: %w", seen.App, err)
	}
	res, err := tx.ExecContext(ctx, `UPDATE secret_leaks SET notified_at = ?
		WHERE app_name = ? AND kind = ? AND name = ? AND dismissed_at = 0 AND (notified_at = 0 OR ? >= notified_at + ?)`,
		now.UnixNano(), seen.App, seen.Kind, seen.Name, now.UnixNano(), window.Nanoseconds())
	if err != nil {
		return SecretLeak{}, false, fmt.Errorf("store: mark secret leak alert for %q: %w", seen.App, err)
	}
	due, err := res.RowsAffected()
	if err != nil {
		return SecretLeak{}, false, fmt.Errorf("store: mark secret leak alert for %q: %w", seen.App, err)
	}
	out, err := scanSecretLeak(tx.QueryRowContext(ctx, leakRowSelect+` WHERE app_name = ? AND kind = ? AND name = ?`, seen.App, seen.Kind, seen.Name))
	if err != nil {
		return SecretLeak{}, false, fmt.Errorf("store: read secret leak for %q: %w", seen.App, err)
	}
	if err := tx.Commit(); err != nil {
		return SecretLeak{}, false, fmt.Errorf("store: record secret leak: %w", err)
	}
	return out, due > 0, nil
}

const leakRowSelect = `SELECT id, app_name, kind, name, first_seen, last_seen, hit_count, dismissed_at FROM secret_leaks`

func scanSecretLeak(row interface{ Scan(...any) error }) (SecretLeak, error) {
	var l SecretLeak
	var first, last, dismissed int64
	if err := row.Scan(&l.ID, &l.App, &l.Kind, &l.Name, &first, &last, &l.Count, &dismissed); err != nil {
		return SecretLeak{}, err
	}
	l.FirstSeen, l.LastSeen = time.Unix(0, first).UTC(), time.Unix(0, last).UTC()
	if dismissed > 0 {
		l.DismissedAt = time.Unix(0, dismissed).UTC()
	}
	return l, nil
}

// ListSecretLeaks returns app's records newest first, with dismissed ones only on request.
func (db *DB) ListSecretLeaks(ctx context.Context, app string, includeDismissed bool) (out []SecretLeak, err error) {
	rows, err := db.reader().QueryContext(ctx, leakRowSelect+` WHERE app_name = ? AND (? OR dismissed_at = 0) ORDER BY last_seen DESC, id`, app, includeDismissed)
	if err != nil {
		return nil, fmt.Errorf("store: list secret leaks for %q: %w", app, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		l, err := scanSecretLeak(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan secret leak: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// DismissSecretLeak hides one of app's records; another app's id reads as not found.
func (db *DB) DismissSecretLeak(ctx context.Context, app, id string, now time.Time) error {
	res, err := db.ExecContext(ctx, `UPDATE secret_leaks SET dismissed_at = ?, notified_at = max(notified_at, 1) WHERE app_name = ? AND id = ?`, now.UnixNano(), app, id)
	if err != nil {
		return fmt.Errorf("store: dismiss secret leak for %q: %w", app, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: dismiss secret leak for %q: %w", app, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: %s", ErrSecretLeakNotFound, id)
	}
	return nil
}

// ResolveSecretLeak closes one of app's records as fixed at since. It refuses when the secret was seen after
// since, and any later hit reopens the record without the quiet window.
func (db *DB) ResolveSecretLeak(ctx context.Context, app, id string, since time.Time) error {
	res, err := db.ExecContext(ctx, `UPDATE secret_leaks SET dismissed_at = ?, notified_at = 0 WHERE app_name = ? AND id = ? AND last_seen <= ?`,
		since.UnixNano(), app, id, since.UnixNano())
	if err != nil {
		return fmt.Errorf("store: resolve secret leak for %q: %w", app, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: resolve secret leak for %q: %w", app, err)
	}
	if n > 0 {
		return nil
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM secret_leaks WHERE app_name = ? AND id = ?)`, app, id).Scan(&exists); err != nil {
		return fmt.Errorf("store: resolve secret leak for %q: %w", app, err)
	}
	if !exists {
		return fmt.Errorf("%w: %s", ErrSecretLeakNotFound, id)
	}
	return fmt.Errorf("%w: %s", ErrSecretLeakSeenAgain, id)
}
