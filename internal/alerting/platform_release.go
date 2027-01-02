package alerting

import (
	"context"
	"fmt"
	"time"
)

const noticeSentPrefix = "notice-sent-"

// NoticeMarks remembers which one-off platform notices already went out.
type NoticeMarks interface {
	NoticeSent(ctx context.Context, key string) bool
	MarkNoticeSent(ctx context.Context, key string)
}

// NoticeSend delivers text to the channels and reports how many accepted it.
type NoticeSend func(ctx context.Context, channelIDs []string, text string) (accepted int, failure string)

// NoticeSent reports whether the notice named key already went out.
func (db *DB) NoticeSent(ctx context.Context, key string) bool {
	// ref: e8888c3e5d30
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alert_default_seeds WHERE key = ?`, noticeSentPrefix+key).Scan(&n); err != nil {
		// Unreadable counts as sent, so a broken read never repeats a message.
		return true
	}
	return n > 0
}

// MarkNoticeSent records that the notice named key went out.
func (db *DB) MarkNoticeSent(ctx context.Context, key string) {
	_, _ = db.ExecContext(ctx, `INSERT OR IGNORE INTO alert_default_seeds (key, rule_id, seeded_at) VALUES (?, ?, ?)`,
		noticeSentPrefix+key, "", time.Now().UTC().Format(time.RFC3339Nano))
}

// sendOnce sends text unless key was sent before; it stays unmarked until a channel accepts it.
func sendOnce(ctx context.Context, marks NoticeMarks, send NoticeSend, channelIDs []string, key, text string) error {
	if len(channelIDs) == 0 || marks.NoticeSent(ctx, key) {
		return nil
	}
	accepted, failure := send(ctx, channelIDs, text)
	if accepted <= 0 {
		return fmt.Errorf("alerting: notice %s not delivered: %s", key, failure)
	}
	marks.MarkNoticeSent(ctx, key)
	return nil
}

// PlatformRelease tells the chosen channels once about each new release.
type PlatformRelease struct {
	Marks    NoticeMarks
	Channels func(ctx context.Context) []string
	Send     NoticeSend
}

// Wanted reports whether any channel asked for release notices.
func (p *PlatformRelease) Wanted(ctx context.Context) bool { return len(p.Channels(ctx)) > 0 }

// Notify sends the message for latest unless it already went out.
func (p *PlatformRelease) Notify(ctx context.Context, current, latest, url string) error {
	if latest == "" {
		return nil
	}
	text := fmt.Sprintf("A new Levelrail release is available: %s (running %s).", latest, current)
	if url != "" {
		text += "\n" + url
	}
	return sendOnce(ctx, p.Marks, p.Send, p.Channels(ctx), "release-"+latest, text)
}
