// Package store is the embedded SQLite state layer: WAL mode,
// modernc.org/sqlite (pure Go, no cgo, keeps cross-compiling the
// control plane binary trivial), forward-only versioned migrations.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// DB wraps a *sql.DB opened against a single SQLite file, WAL mode and
// foreign keys on, migrated to the latest version before Open returns.
type DB struct {
	*sql.DB
	// fenceLocks holds one mutex per database name; see LockDatabaseFence.
	fenceLocks sync.Map
	m          *dbMetrics
	// ro is the read-only pool for dashboard-style SELECTs; nil means reads
	// share the single writer connection (in-memory databases, pool disabled).
	ro *sql.DB
	// attemptObs is the optional shadow release hook; see SetAttemptObserver.
	attemptObs atomic.Pointer[AttemptObserver]
	// rolloutObs hears rollout results; see SetRolloutObserver.
	rolloutObs atomic.Pointer[RolloutObserver]
	// announced holds attempt ids already seen serving, so a mismatch flap stays quiet.
	announced sync.Map
	// changeObs tells the dashboard change stream which row family was written.
	changeObs atomic.Pointer[ChangeNotifier]
	// deletedHook drops in-memory state tied to a deleted app's name.
	deletedHook atomic.Pointer[func(name string)]
	// resourceBoot makes the resource version jump happen once per open handle.
	resourceBoot sync.Once
	// touches batches advisory last-seen writes; nil writes through.
	touches *touchBuffer
	// testPrune paces and serializes test history retention.
	testPrune testPruneState
	// imageGuard vets an image before it becomes an app's desired image; see SetDesiredImageGuard.
	imageGuard atomic.Pointer[DesiredImageGuard]
	// nameGuard vets the name of a new app or database; see SetNewNameGuard.
	nameGuard atomic.Pointer[NewNameGuard]
}

// Open opens (creating if needed) the SQLite database at path, applies
// pragmas, and runs every pending migration. path is a plain filesystem
// path, not a DSN; Open builds the DSN itself so callers never need to
// know the pragma query-string format.
func Open(ctx context.Context, path string, opts ...OpenOption) (*DB, error) {
	var cfg openConfig
	for _, o := range opts {
		o(&cfg)
	}
	restrictDBFile(path)
	seedFromTemplate(ctx, path, opts)
	dsn := dsn(path)

	sqlDB, err := sql.Open(timedDriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}

	// SQLite allows only one writer at a time; a single shared connection
	// avoids SQLITE_BUSY from this process's own concurrent goroutines
	// contending with each other (separate from the busy_timeout pragma,
	// which handles contention from other processes/connections).
	sqlDB.SetMaxOpenConns(1)

	db := &DB{DB: sqlDB, m: newDBMetrics(path), touches: newTouchBuffer()}

	if err := db.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("store: ping %s: %w", path, err)
	}

	if err := db.migrate(ctx, cfg); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("store: migrate %s: %w", path, err)
	}
	// Best effort and idempotent: a failed backfill must never block startup.
	if db.customTemplateHasTeamColumn(ctx) {
		if _, err := db.backfillCustomTemplateTeams(ctx); err != nil {
			slog.Warn("store: backfill custom template teams failed", slog.String("error", err.Error()))
		}
	}

	db.ro = openReadPool(ctx, path)

	return db, nil
}

// restrictDBFile creates the database 0600 (SQLite gives -wal and -shm the same
// mode) and tightens an existing one, so token hashes and ciphertext are never world readable.
func restrictDBFile(path string) {
	if path == "" || strings.HasPrefix(path, ":") || strings.HasPrefix(path, "file:") {
		return
	}
	if f, err := os.OpenFile(path, //nolint:gosec // path is the operator-configured database location
		os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		_ = f.Close()
	}
	_ = os.Chmod(path, 0o600)
}

// EnvDBSynchronous sets PRAGMA synchronous (OFF or NORMAL only); unset keeps the default.
const EnvDBSynchronous = "LEVELRAIL_DB_SYNCHRONOUS"

func dsn(path string) string {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(ON)")
	// Test binaries relax fsync through this env; production leaves it unset and keeps SQLite's default.
	if mode := strings.ToUpper(os.Getenv(EnvDBSynchronous)); mode == "OFF" || mode == "NORMAL" {
		q.Add("_pragma", "synchronous("+mode+")")
	}
	q.Add("_pragma", "journal_size_limit("+strconv.Itoa(walSizeLimitBytes)+")")
	return "file:" + path + "?" + q.Encode()
}

type openConfig struct {
	preMigrate PreMigrateHook
	ceiling    int
	skip       map[int]bool
}

// OpenOption customizes Open.
type OpenOption func(*openConfig)

// PreMigrateHook runs before pending migrations are applied to an existing
// database, with the current and target schema versions.
type PreMigrateHook func(ctx context.Context, db *DB, from, to int)

// WithPreMigrateHook registers a hook that runs only when an existing
// database has migrations pending (never for a brand new one).
func WithPreMigrateHook(h PreMigrateHook) OpenOption {
	return func(c *openConfig) { c.preMigrate = h }
}

// WithMigrationSkip leaves the given versions unapplied, so upgrade tests can
// model migrations added out of order after a release tag.
func WithMigrationSkip(versions ...int) OpenOption {
	return func(c *openConfig) {
		c.skip = make(map[int]bool, len(versions))
		for _, v := range versions {
			c.skip[v] = true
		}
	}
}

// WithMigrationCeiling stops migrating after version, so upgrade tests can
// build the schema an older release shipped. Zero means no ceiling.
func WithMigrationCeiling(version int) OpenOption {
	return func(c *openConfig) { c.ceiling = version }
}
