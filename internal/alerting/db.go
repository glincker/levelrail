// Package alerting implements threshold rules over internal/telemetry's
// metrics and logs, and crashloop detection as a built-in rule kind
// sharing the same evaluate/notify path rather than a separate mechanism.
package alerting

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"

	"github.com/glincker/levelrail/internal/whlog"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// DB wraps alerting.db, kept apart from levelrail.db and telemetry.db because rule evaluation writes on every tick.
type DB struct {
	*sql.DB

	// onHistory runs after a history row is written, so the dashboard can follow the inbox live.
	onHistory atomic.Pointer[func()]
	// onHistoryItem receives the new row id, so a live client can name the item.
	onHistoryItem atomic.Pointer[func(id string)]
	// onDelivery runs after a channel delivery record is written, so a failing streak can be checked.
	onDelivery atomic.Pointer[func(ctx context.Context, channelID string)]
	// attempts mirrors HTTP channel deliveries into the shared webhook attempt log.
	attempts atomic.Pointer[whlog.Sink]

	secretsMu      sync.RWMutex
	channelSecrets ChannelSecrets
	pluginIdentity PluginIdentity

	// channelMu keeps a channel's kind, sealed credential and plugin binding in step across a save and a reveal.
	channelMu sync.RWMutex
}

// Open opens (creating if needed) the SQLite database at path, applies
// pragmas, and runs every pending migration, matching internal/store and
// internal/telemetry's own Open functions exactly.
func Open(ctx context.Context, path string) (*DB, error) {
	dsn := dsn(path)

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("alerting: open %s: %w", path, err)
	}

	sqlDB.SetMaxOpenConns(1)

	db := &DB{DB: sqlDB}

	if err := db.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("alerting: ping %s: %w", path, err)
	}

	if err := db.migrate(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("alerting: migrate %s: %w", path, err)
	}

	return db, nil
}

func dsn(path string) string {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	// notification_channels' channel_id FK (migrations/0004) needs this on
	// to actually clear on delete, matching internal/store's own pragma.
	q.Add("_pragma", "foreign_keys(ON)")
	return "file:" + path + "?" + q.Encode()
}

// SetHistoryNotifier installs fn, called after every recorded history row; nil removes it.
func (db *DB) SetHistoryNotifier(fn func()) {
	if fn == nil {
		db.onHistory.Store(nil)
		return
	}
	db.onHistory.Store(&fn)
}

// SetHistoryItemNotifier installs fn, called with the id of every recorded history row; nil removes it.
func (db *DB) SetHistoryItemNotifier(fn func(id string)) {
	if fn == nil {
		db.onHistoryItem.Store(nil)
		return
	}
	db.onHistoryItem.Store(&fn)
}

// SetAttemptSink routes HTTP channel deliveries into the webhook attempt log; nil turns it off.
func (db *DB) SetAttemptSink(s *whlog.Sink) { db.attempts.Store(s) }

// SetDeliveryNotifier installs fn, called after every recorded channel delivery; nil removes it.
func (db *DB) SetDeliveryNotifier(fn func(ctx context.Context, channelID string)) {
	if fn == nil {
		db.onDelivery.Store(nil)
		return
	}
	db.onDelivery.Store(&fn)
}
