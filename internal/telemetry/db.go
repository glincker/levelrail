// Package telemetry is the node-local metrics store, decided in
// ADR 009: a dedicated SQLite database (telemetry.db, separate from
// internal/store's levelrail.db) holding container resource-usage
// samples, queried in place rather than shipped anywhere centrally.
// Keeping metrics node-local instead of centralizing them is what keeps
// idle cost near zero as the number of managed apps grows.
package telemetry

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// DB wraps a *sql.DB opened against telemetry.db: WAL mode, migrated to
// the latest version before Open returns. Deliberately a separate type
// from store.DB, not a shared one: ADR 009 keeps this on its own SQLite
// file precisely so its write pattern (a batch every collection tick)
// never contends with internal/store's own WAL.
type DB struct {
	*sql.DB
	reader         *sql.DB // read-only pool so queries never queue behind the writer connection
	tiers          *TierConfig
	rawRetentionFn func() time.Duration
	clock          func() time.Time
	// budgetMu serializes budget passes: each plans from current usage, so overlapping ones would cut past the floors.
	budgetMu sync.Mutex
	// spanFeed, when set, receives every span batch after it is stored.
	spanFeed atomic.Pointer[SpanBroadcaster]
}

// Open opens (creating if needed) the SQLite database at path, applies
// pragmas, and runs every pending migration. path is a plain filesystem
// path, not a DSN, matching internal/store.Open's own shape.
func Open(ctx context.Context, path string) (*DB, error) {
	dsn := dsn(path)

	// Immediate: a deferred transaction that reads first fails with a busy
	// snapshot that busy_timeout never retries, losing the batch.
	sqlDB, err := sql.Open("sqlite", dsn+"&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("telemetry: open %s: %w", path, err)
	}

	// SQLite allows only one writer at a time; a single shared
	// connection avoids SQLITE_BUSY from this process's own concurrent
	// goroutines (the collector, a retention sweep, a query handler)
	// contending with each other, the same reasoning internal/store.Open
	// already applies.
	sqlDB.SetMaxOpenConns(1)

	db := &DB{DB: sqlDB}

	if err := db.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("telemetry: ping %s: %w", path, err)
	}

	if err := db.migrate(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("telemetry: migrate %s: %w", path, err)
	}

	db.openReader(path)
	return db, nil
}

// EnvReadConns sizes the telemetry read-only pool; 0 sends reads to the writer connection.
const (
	EnvReadConns     = "APP_TELEMETRY_READ_CONNS"
	defaultReadConns = 4
)

func (db *DB) openReader(path string) {
	n := defaultReadConns
	if v, err := strconv.Atoi(os.Getenv(EnvReadConns)); err == nil && v >= 0 {
		n = v
	}
	if n == 0 {
		return
	}
	r, err := sql.Open("sqlite", dsn(path)+"&_pragma=query_only(1)")
	if err != nil {
		return
	}
	r.SetMaxOpenConns(n)
	db.reader = r
}

// QueryContext runs reads on the read pool when there is one.
func (db *DB) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	if db.reader != nil {
		return db.reader.QueryContext(ctx, q, args...)
	}
	return db.DB.QueryContext(ctx, q, args...)
}

// QueryRowContext runs reads on the read pool when there is one.
func (db *DB) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	if db.reader != nil {
		return db.reader.QueryRowContext(ctx, q, args...)
	}
	return db.DB.QueryRowContext(ctx, q, args...)
}

// Close closes the read pool and the writer connection.
func (db *DB) Close() error {
	if db.reader != nil {
		_ = db.reader.Close()
	}
	return db.DB.Close()
}

func dsn(path string) string {
	q := url.Values{}
	// Only takes effect on a new file; existing databases are never vacuumed to switch it.
	q.Add("_pragma", "auto_vacuum(INCREMENTAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	return "file:" + path + "?" + q.Encode()
}
