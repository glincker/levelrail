package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"fmt"
	"time"
)

// AttentionEpisode is one warning from the time it opened to the time it cleared.
type AttentionEpisode struct {
	ID, Key, Kind, Resource, Severity, Title, Detail, Link, App string
	// ReadVisible is set when a read only viewer of the whole server sees this item too.
	ReadVisible                                                                      bool
	Silenced                                                                         bool
	SilencedBy                                                                       string
	OpenedAt, MissingSince, ClearedAt, NotifiedAt, ResolvedNotifiedAt, NextAttemptAt time.Time
	Attempts                                                                         int
	SendError                                                                        string
	// EventOpenedAt is when event webhooks were told it opened, zero if never.
	EventOpenedAt time.Time
}

// NewAttentionEpisodeID mints an opaque episode id.
func NewAttentionEpisodeID() (string, error) {
	// ref: 6f65ac8f6084
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("store: generate attention episode id: %w", err)
	}
	return "ep_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// Fixed width so the text columns sort by time.
const attentionTimeLayout = "2006-01-02T15:04:05.000000000Z"

func attentionTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(attentionTimeLayout)
}

const attentionEpisodeColumns = `id, item_key, kind, resource, severity, title, detail, link, app, read_visible, silenced, silenced_by,
	opened_at, missing_since, cleared_at, notified_at, resolved_notified_at, attempts, next_attempt_at, send_error, event_opened_at`

// SaveAttentionEpisode inserts the episode or replaces the row with the same id.
func (db *DB) SaveAttentionEpisode(ctx context.Context, e AttentionEpisode) error {
	_, err := db.ExecContext(ctx, `INSERT INTO attention_episodes (`+attentionEpisodeColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET severity = excluded.severity, title = excluded.title, detail = excluded.detail,
			link = excluded.link, app = excluded.app, read_visible = excluded.read_visible, silenced = excluded.silenced,
			silenced_by = excluded.silenced_by, missing_since = excluded.missing_since, cleared_at = excluded.cleared_at,
			notified_at = excluded.notified_at, resolved_notified_at = excluded.resolved_notified_at,
			attempts = excluded.attempts, next_attempt_at = excluded.next_attempt_at, send_error = excluded.send_error,
			event_opened_at = excluded.event_opened_at`,
		e.ID, e.Key, e.Kind, e.Resource, e.Severity, e.Title, e.Detail, e.Link, e.App, e.ReadVisible, e.Silenced, e.SilencedBy,
		attentionTime(e.OpenedAt), attentionTime(e.MissingSince), attentionTime(e.ClearedAt), attentionTime(e.NotifiedAt),
		attentionTime(e.ResolvedNotifiedAt), e.Attempts, attentionTime(e.NextAttemptAt), e.SendError,
		attentionTime(e.EventOpenedAt))
	if err != nil {
		return fmt.Errorf("store: save attention episode %q: %w", e.Key, err)
	}
	return nil
}

// ListLiveAttentionEpisodes returns open episodes plus cleared ones that still owe a resolved message.
func (db *DB) ListLiveAttentionEpisodes(ctx context.Context) ([]AttentionEpisode, error) {
	return db.queryAttentionEpisodes(ctx, `SELECT `+attentionEpisodeColumns+` FROM attention_episodes
		WHERE cleared_at = '' OR (notified_at <> '' AND resolved_notified_at = '' AND silenced = 0)
		ORDER BY opened_at`)
}

// ListAttentionEpisodes returns the newest episodes first; openOnly keeps those not cleared.
func (db *DB) ListAttentionEpisodes(ctx context.Context, openOnly bool, limit int) ([]AttentionEpisode, error) {
	q := `SELECT ` + attentionEpisodeColumns + ` FROM attention_episodes`
	if openOnly {
		q += ` WHERE cleared_at = ''`
	}
	return db.queryAttentionEpisodes(ctx, q+` ORDER BY opened_at DESC LIMIT ?`, limit)
}

// CountAttentionMessages counts messages sent since a time; rows sharing a send time are one summary.
func (db *DB) CountAttentionMessages(ctx context.Context, since time.Time) (int, error) {
	var n int
	s := attentionTime(since)
	err := db.reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM (
		SELECT notified_at AS at FROM attention_episodes WHERE notified_at >= ?
		UNION SELECT resolved_notified_at FROM attention_episodes WHERE resolved_notified_at >= ?)`, s, s).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: count attention messages: %w", err)
	}
	return n, nil
}

// AttentionWeek reports how many episodes opened and cleared since a time, and those still open, worst first.
func (db *DB) AttentionWeek(ctx context.Context, since time.Time, top int) (opened, resolved int, open []AttentionEpisode, err error) {
	s := attentionTime(since)
	err = db.reader().QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM attention_episodes WHERE opened_at >= ?),
		(SELECT COUNT(*) FROM attention_episodes WHERE cleared_at >= ?)`, s, s).Scan(&opened, &resolved)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("store: count attention week: %w", err)
	}
	open, err = db.queryAttentionEpisodes(ctx, `SELECT `+attentionEpisodeColumns+` FROM attention_episodes WHERE cleared_at = ''
		ORDER BY CASE severity WHEN 'critical' THEN 0 WHEN 'warning' THEN 1 ELSE 2 END, opened_at LIMIT ?`, top)
	return opened, resolved, open, err
}

// PruneAttentionEpisodes drops episodes cleared before the cutoff.
func (db *DB) PruneAttentionEpisodes(ctx context.Context, before time.Time) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM attention_episodes WHERE cleared_at <> '' AND cleared_at < ?`, attentionTime(before)); err != nil {
		return fmt.Errorf("store: prune attention episodes: %w", err)
	}
	return nil
}

func (db *DB) queryAttentionEpisodes(ctx context.Context, q string, args ...any) ([]AttentionEpisode, error) {
	rows, err := db.reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list attention episodes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AttentionEpisode
	for rows.Next() {
		e, err := scanAttentionEpisode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate attention episodes: %w", err)
	}
	return out, nil
}

func scanAttentionEpisode(rows *sql.Rows) (AttentionEpisode, error) {
	var e AttentionEpisode
	var opened, missing, cleared, notified, resolved, next, announced string
	if err := rows.Scan(&e.ID, &e.Key, &e.Kind, &e.Resource, &e.Severity, &e.Title, &e.Detail, &e.Link, &e.App, &e.ReadVisible,
		&e.Silenced, &e.SilencedBy, &opened, &missing, &cleared, &notified, &resolved, &e.Attempts, &next, &e.SendError, &announced); err != nil {
		return e, fmt.Errorf("store: scan attention episode: %w", err)
	}
	for _, f := range []struct {
		src string
		dst *time.Time
	}{{opened, &e.OpenedAt}, {missing, &e.MissingSince}, {cleared, &e.ClearedAt}, {notified, &e.NotifiedAt},
		{resolved, &e.ResolvedNotifiedAt}, {next, &e.NextAttemptAt}, {announced, &e.EventOpenedAt}} {
		if f.src == "" {
			continue
		}
		t, err := time.Parse(attentionTimeLayout, f.src)
		if err != nil {
			return e, fmt.Errorf("store: parse attention episode time: %w", err)
		}
		*f.dst = t
	}
	return e, nil
}
