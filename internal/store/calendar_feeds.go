package store

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrCalendarFeedNotFound covers unknown, replaced and revoked links alike.
var ErrCalendarFeedNotFound = errors.New("store: calendar feed not found")

// CalendarFeed is a user's private feed link. The token itself is never stored.
type CalendarFeed struct {
	UserID    string
	TokenHash string
	TokenID   string
	CreatedAt time.Time
}

// SaveCalendarFeed stores a user's link, replacing any earlier one so the old URL stops working.
func (db *DB) SaveCalendarFeed(ctx context.Context, f CalendarFeed) error {
	// ref: 8e91eb6d10e6
	if _, err := db.ExecContext(ctx, `INSERT INTO calendar_feeds (user_id, token_hash, token_id, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET token_hash = excluded.token_hash, token_id = excluded.token_id, created_at = excluded.created_at`,
		f.UserID, f.TokenHash, f.TokenID, f.CreatedAt.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("store: save calendar feed: %w", err)
	}
	return nil
}

func (db *DB) calendarFeed(ctx context.Context, where, arg string) (CalendarFeed, error) {
	var f CalendarFeed
	var created string
	err := db.QueryRowContext(ctx, `SELECT user_id, token_hash, token_id, created_at FROM calendar_feeds WHERE `+where+` = ?`, arg).
		Scan(&f.UserID, &f.TokenHash, &f.TokenID, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return CalendarFeed{}, ErrCalendarFeedNotFound
	}
	if err != nil {
		return CalendarFeed{}, fmt.Errorf("store: load calendar feed: %w", err)
	}
	f.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return f, nil
}

// ResolveCalendarFeed finds a link by token hash, compared again in constant time after the indexed lookup.
func (db *DB) ResolveCalendarFeed(ctx context.Context, tokenHash string) (CalendarFeed, error) {
	f, err := db.calendarFeed(ctx, "token_hash", tokenHash)
	if err == nil && subtle.ConstantTimeCompare([]byte(f.TokenHash), []byte(tokenHash)) != 1 {
		return CalendarFeed{}, ErrCalendarFeedNotFound
	}
	return f, err
}

// GetCalendarFeed returns a user's link.
func (db *DB) GetCalendarFeed(ctx context.Context, userID string) (CalendarFeed, error) {
	return db.calendarFeed(ctx, "user_id", userID)
}

// DeleteCalendarFeed revokes a user's link and reports whether one existed.
func (db *DB) DeleteCalendarFeed(ctx context.Context, userID string) (bool, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM calendar_feeds WHERE user_id = ?`, userID)
	if err != nil {
		return false, fmt.Errorf("store: delete calendar feed: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
