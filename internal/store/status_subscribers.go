package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Subscriber states of the status page mailing list.
const (
	SubscriberPending   = "pending"
	SubscriberConfirmed = "confirmed"
)

// ErrStatusSubscriberNotFound is returned when a subscriber id does not exist.
var ErrStatusSubscriberNotFound = errors.New("store: status subscriber not found")

// StatusSubscriber is one email address on the status page mailing list.
type StatusSubscriber struct {
	ID          string
	Email       string
	Status      string
	CreatedAt   time.Time
	ConfirmedAt *time.Time
}

// UpsertStatusSubscriber stores a pending subscription with a fresh token hash. It reports true
// without changing anything when the address is already confirmed, or when its pending token was
// issued less than cooldown ago, so callers answer the same and send no mail. Expired pending rows are pruned.
func (db *DB) UpsertStatusSubscriber(ctx context.Context, id, email, tokenHash string, expires, now time.Time, cooldown time.Duration) (bool, error) {
	// ref: 0fd2fefbfe2a
	email = strings.ToLower(email)
	if _, perr := db.ExecContext(ctx, `DELETE FROM status_subscribers WHERE status = 'pending' AND token_expires_at < ?`, now.Unix()); perr != nil {
		return false, fmt.Errorf("store: prune status subscribers: %w", perr)
	}
	var status string
	var oldExpires int64
	err := db.QueryRowContext(ctx, `SELECT status, token_expires_at FROM status_subscribers WHERE email = ?`, email).Scan(&status, &oldExpires)
	switch {
	case err == nil && status == SubscriberConfirmed:
		return true, nil
	case err == nil && oldExpires > expires.Add(-cooldown).Unix():
		return true, nil
	case err == nil:
		_, err = db.ExecContext(ctx, `UPDATE status_subscribers SET token_hash = ?, token_expires_at = ? WHERE email = ?`, tokenHash, expires.Unix(), email)
	case errors.Is(err, sql.ErrNoRows):
		_, err = db.ExecContext(ctx, `INSERT INTO status_subscribers (id, email, status, token_hash, token_expires_at, created_at) VALUES (?, ?, 'pending', ?, ?, ?)`,
			id, email, tokenHash, expires.Unix(), now.Unix())
	}
	if err != nil {
		return false, fmt.Errorf("store: save status subscriber: %w", err)
	}
	return false, nil
}

// ConfirmStatusSubscriber redeems a token once and returns whether it matched a live pending subscription.
func (db *DB) ConfirmStatusSubscriber(ctx context.Context, tokenHash string, now time.Time) (bool, error) {
	if tokenHash == "" {
		return false, nil
	}
	res, err := db.ExecContext(ctx, `UPDATE status_subscribers SET status = 'confirmed', token_hash = '', confirmed_at = ?
		WHERE token_hash = ? AND status = 'pending' AND token_expires_at > ?`, now.Unix(), tokenHash, now.Unix())
	if err != nil {
		return false, fmt.Errorf("store: confirm status subscriber: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ListStatusSubscribers returns every subscriber, newest first.
func (db *DB) ListStatusSubscribers(ctx context.Context) ([]StatusSubscriber, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, email, status, created_at, confirmed_at FROM status_subscribers ORDER BY created_at DESC, email`)
	if err != nil {
		return nil, fmt.Errorf("store: list status subscribers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []StatusSubscriber
	for rows.Next() {
		var s StatusSubscriber
		var created, confirmed int64
		if err := rows.Scan(&s.ID, &s.Email, &s.Status, &created, &confirmed); err != nil {
			return nil, fmt.Errorf("store: scan status subscriber: %w", err)
		}
		s.CreatedAt = time.Unix(created, 0).UTC()
		if confirmed > 0 {
			t := time.Unix(confirmed, 0).UTC()
			s.ConfirmedAt = &t
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// DeleteStatusSubscriber removes one subscriber.
func (db *DB) DeleteStatusSubscriber(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM status_subscribers WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete status subscriber: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrStatusSubscriberNotFound
	}
	return nil
}

// ListDeliverableStatusSubscribers returns confirmed addresses that have not opted out of mail.
func (db *DB) ListDeliverableStatusSubscribers(ctx context.Context) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT email FROM status_subscribers WHERE status = 'confirmed'
		AND email NOT IN (SELECT email FROM mail_suppressions) ORDER BY email`)
	if err != nil {
		return nil, fmt.Errorf("store: list deliverable status subscribers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, fmt.Errorf("store: scan status subscriber: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
