package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Supported managed database engines. internal/spec's own engine list
// (app.yaml declarative support) is tracked separately and not
// guaranteed to match this one: Dragonfly and ClickHouse are available
// here but not yet in internal/spec.
const (
	EnginePostgres    = "postgres"
	EngineRedis       = "redis"
	EngineMySQL       = "mysql"
	EngineMongoDB     = "mongodb"
	EngineDocumentDB  = "documentdb"
	EngineDynamoDB    = "dynamodb"
	EngineMariaDB     = "mariadb"
	EngineKeyDB       = "keydb"
	EngineDragonfly   = "dragonfly"
	EngineClickHouse  = "clickhouse"
	EngineValkey      = "valkey"
	EngineMeilisearch = "meilisearch"
	EngineQdrant      = "qdrant"
	EngineTypesense   = "typesense"
	EngineMemcached   = "memcached"
	EngineNATS        = "nats"
	EngineRabbitMQ    = "rabbitmq"
)

// EngineSupportsBackups reports whether engine keeps data a backup can
// capture. Memcached holds only an in-memory cache. DynamoDB local has no dump path until the JSON export lands.
func EngineSupportsBackups(engine string) bool {
	return engine != EngineMemcached && engine != EngineDynamoDB
}

// IsSearchEngine reports whether engine is an HTTP API search or vector
// engine authenticated by one generated API key.
func IsSearchEngine(engine string) bool {
	switch engine {
	case EngineMeilisearch, EngineQdrant, EngineTypesense:
		return true
	}
	return false
}

// IsRedisFamily reports whether engine speaks the Redis wire protocol and
// runs passwordless with an RDB dump, the shared code path for backup,
// URLs and the key-value viewer.
func IsRedisFamily(engine string) bool {
	switch engine {
	case EngineRedis, EngineKeyDB, EngineDragonfly, EngineValkey:
		return true
	}
	return false
}

// DesiredDatabase is what a future database controller
// reconciles a managed database container against. No credentials field:
// see the comment in migrations/0003_desired_databases.sql for why.
type DesiredDatabase struct {
	// HasWriterFence is read only here: only the database copy methods change it.
	HasWriterFence bool
	Name           string
	Engine         string
	Version        string
	// InstanceID and CreatedAt identify this incarnation of the name, so a
	// later database reusing the name cannot restore this one's backups.
	// Set once on insert and never changed by SaveDesiredDatabase.
	InstanceID string
	CreatedAt  string
	// UpdatedAt moves on every save of the desired state, never on what a reconcile pass observes.
	UpdatedAt string
	// WALRoot keys this incarnation's shipped WAL; empty for databases created before it, which keep the name.
	WALRoot string
	// NodeID: see DesiredService.NodeID's own doc comment, identical
	// meaning and identical "SaveDesiredDatabase never writes it, only
	// UpdateDatabaseNode does" exception below.
	NodeID string
	// ProjectID: see DesiredService.ProjectID's own doc comment,
	// identical meaning and identical "SaveDesiredDatabase never writes
	// it, only UpdateDatabaseProject does" exception below.
	ProjectID string
	// BackupTargetID, BackupSchedule, BackupRetain: wave-2 roadmap item 6,
	// scheduled backups (migrations/0023_scheduled_backups.sql). Same
	// "SaveDesiredDatabase never writes it, only SetDatabaseBackupSchedule
	// does" exception NodeID/ProjectID already establish above, applied
	// to the three columns internal/backup.Scheduler reads every tick.
	// BackupTargetID is "" when no backup_targets row is configured
	// (SQL NULL, mirroring ProjectID's own empty-string-means-NULL
	// convention); BackupSchedule is "" when no cron schedule is set
	// (SQL '', mirroring NodeID's own empty-string-is-the-real-value
	// convention, see the migration's own doc comment for why the two
	// columns deliberately use different null-ness conventions);
	// BackupRetain is 0, meaning "keep every successful backup, prune
	// nothing."
	BackupTargetID string
	BackupSchedule string
	// BackupTimezone is the IANA zone the cron is read in; "" is UTC.
	BackupTimezone string
	// BackupPaused keeps the schedule configured but stops the scheduler from running it.
	BackupPaused bool
	// BackupSkippedAt and BackupSkipReason are written only by SetDatabaseBackupSkip.
	BackupSkippedAt, BackupSkipReason string
	BackupRetain                      int
	// BackupRetainDays is a second, independent retention dimension
	// (migrations/0059_backup_retain_days.sql): 0 means no age limit,
	// mirroring BackupRetain's own zero-means-unlimited convention.
	BackupRetainDays int
	// PubliclyAccessible, PublicPort: whether this database's container
	// port is bound to a host port so an operator's own database GUI
	// tool can connect to it directly, not just from inside the Docker
	// network (migrations/0026_database_public_access.sql). Same
	// "SaveDesiredDatabase never writes it, only
	// SetDatabasePublicAccess does" exception NodeID/ProjectID/
	// BackupSchedule already establish. PublicPort is 0 when
	// PubliclyAccessible is false (SQL NULL).
	PubliclyAccessible bool
	PublicPort         int
	// PublicBindAddress picks which network interface PublicPort binds to
	// (migrations/0104_database_public_bind_address.sql): "private",
	// "public", or a literal IP, see internal/bindaddr.Resolve. Same
	// SetDatabasePublicAccess-only-writer exception as PublicPort; "" when
	// PubliclyAccessible is false (SQL NULL).
	PublicBindAddress string

	// Resources caps this database's memory and CPU, the same
	// *ServiceResources type and JSON-column storage
	// DesiredService.Resources already establishes (migrations/
	// 0028_desired_databases_resources.sql mirrors 0002's reasoning).
	// Unlike NodeID/ProjectID/the backup fields above, this is ordinary
	// desired state: SaveDesiredDatabase writes it on every save, the
	// same "whole record, not a special exception" treatment
	// DesiredService.Resources gets from SaveDesiredService.
	Resources *ServiceResources

	// Suspended: see DesiredService.Suspended's own doc comment, identical
	// meaning and identical "SaveDesiredDatabase never writes it, only
	// UpdateDatabaseSuspended does" exception NodeID/ProjectID already
	// establish above (migrations/0094_database_suspended.sql).
	Suspended bool

	// PITREnabled/PITREnabledAt (migrations/0115_database_pitr.sql):
	// whether this database's reconciler should run it with WAL
	// archiving on, and when that was turned on. Same
	// SaveDesiredDatabase-never-writes-it exception as NodeID/
	// BackupSchedule/Suspended above; only SetDatabasePITR writes these
	// two. PITREnabledAt is "" whenever PITREnabled is false.
	PITREnabled bool
	// OplogTargetID is the backup target MongoDB oplog capture ships to; "" means off.
	OplogTargetID  string
	OplogEnabledAt string
	// OplogRetentionDays is how long shipped oplog chunks are kept.
	OplogRetentionDays int
	// EngineParams is the applied, validated tuning set the container runs
	// with (migrations/3236). Only ApplyDatabaseEngineParams writes it.
	EngineParams  EngineParamSet
	PITREnabledAt string
	// BaseBackupSchedule is a cron expression for base backups taken
	// independently of the dump schedule; "" ties them to each dump.
	// BaseBackupTargetID falls back to BackupTargetID when empty.
	BaseBackupSchedule string
	BaseBackupTargetID string

	// ExistingVolume is the owner's stored choice ("reuse" or "discard")
	// about a data volume a deleted database of this name left behind;
	// VolumeResolved latches once the reconciler settled that question so a
	// retry never prompts about its own volume.
	ExistingVolume string
	VolumeResolved bool

	// PoolerEnabled runs a transaction pooler beside a Postgres database;
	// only SetDatabasePooler writes it.
	PoolerEnabled bool
	// PoolerPoolSize and PoolerMaxClientConn override the env defaults, 0 = env.
	PoolerPoolSize      int
	PoolerMaxClientConn int
}

// SetDatabasePoolerTuning stores per-database pooler sizing; 0 clears an override.
func (db *DB) SetDatabasePoolerTuning(ctx context.Context, name string, poolSize, maxClientConn int) error {
	res, err := db.ExecContext(ctx, `
		UPDATE desired_databases SET pooler_pool_size = ?, pooler_max_client_conn = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, poolSize, maxClientConn, name)
	if err != nil {
		return fmt.Errorf("store: set pooler tuning for database %q: %w", name, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDatabaseNotFound
	}
	return nil
}

// SetDatabasePooler turns the managed pooler on or off for name.
func (db *DB) SetDatabasePooler(ctx context.Context, name string, enabled bool) error {
	res, err := db.ExecContext(ctx, `
		UPDATE desired_databases SET pooler_enabled = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, enabled, name)
	if err != nil {
		return fmt.Errorf("store: set pooler for database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set pooler for database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrDatabaseNotFound
	}
	return nil
}

// SaveDesiredDatabase creates or fully replaces the desired state for a
// named database, the same whole-record-replacement semantics as
// SaveDesiredService, including the identical NodeID exception
// SaveDesiredService's own doc comment explains.
func (db *DB) SaveDesiredDatabase(ctx context.Context, d DesiredDatabase) error {
	if err := db.checkNewDatabaseName(ctx, d.Name); err != nil {
		return err
	}
	if err := db.checkNewNameKind(ctx, d.Name, NameKindDatabase); err != nil {
		return err
	}
	resourcesJSON, err := json.Marshal(d.Resources)
	if err != nil {
		return fmt.Errorf("store: marshal resources for database %q: %w", d.Name, err)
	}
	instanceID, err := newDatabaseInstanceID()
	if err != nil {
		return fmt.Errorf("store: save desired database %q: %w", d.Name, err)
	}
	if err := forgetDatabaseNameSettings(ctx, db, d.Name); err != nil {
		return fmt.Errorf("store: save desired database %q: %w", d.Name, err)
	}

	_, err = db.execGuarded(ctx, `
		INSERT INTO desired_databases (name, engine, version, resources, node_id, project_id, existing_volume, volume_resolved, instance_id, wal_root, created_at, updated_at)
		VALUES (?, ?, ?, ?, '', NULL, ?, 0, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		ON CONFLICT (name) DO UPDATE SET
			engine = excluded.engine,
			version = excluded.version,
			resources = excluded.resources,
			existing_volume = CASE WHEN excluded.existing_volume <> '' THEN excluded.existing_volume ELSE desired_databases.existing_volume END,
			updated_at = excluded.updated_at
	`, d.Name, d.Engine, d.Version, string(resourcesJSON), d.ExistingVolume, instanceID, newWALRoot(d.Name, instanceID))
	if err != nil {
		return fmt.Errorf("store: save desired database %q: %w", d.Name, err)
	}
	return nil
}

// ErrDatabaseExists is returned by CreateDesiredDatabase when the name is taken.
var ErrDatabaseExists = errors.New("store: database already exists")

// CreateDesiredDatabase inserts a new database and fails with ErrDatabaseExists
// if the name is taken, so two concurrent creates cannot both win.
func (db *DB) CreateDesiredDatabase(ctx context.Context, d DesiredDatabase) error {
	if err := db.checkNewDatabaseName(ctx, d.Name); err != nil {
		return err
	}
	if err := db.checkNewNameKind(ctx, d.Name, NameKindDatabase); err != nil {
		return err
	}
	_, err := insertDesiredDatabase(ctx, db, d)
	return err
}

type execContexter interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// ForgetDatabaseNameSettings drops an earlier database's rows under name. The caller holds the name,
// writes the new database's settings, then calls CreatePreparedDesiredDatabase.
func (db *DB) ForgetDatabaseNameSettings(ctx context.Context, name string) error {
	return forgetDatabaseNameSettings(ctx, db, name)
}

// CreatePreparedDesiredDatabase is CreateDesiredDatabase keeping the settings rows written for d.
func (db *DB) CreatePreparedDesiredDatabase(ctx context.Context, d DesiredDatabase) error {
	if err := db.checkNewNameKind(ctx, d.Name, NameKindDatabase); err != nil {
		return err
	}
	_, err := insertDatabaseRow(ctx, db, d)
	return err
}

// insertDesiredDatabase inserts d on ex and returns its instance ID, or ErrDatabaseExists when the name is taken.
func insertDesiredDatabase(ctx context.Context, ex execContexter, d DesiredDatabase) (string, error) {
	if err := forgetDatabaseNameSettings(ctx, ex, d.Name); err != nil {
		return "", fmt.Errorf("store: create desired database %q: %w", d.Name, err)
	}
	return insertDatabaseRow(ctx, ex, d)
}

func insertDatabaseRow(ctx context.Context, ex execContexter, d DesiredDatabase) (string, error) {
	resourcesJSON, err := json.Marshal(d.Resources)
	if err != nil {
		return "", fmt.Errorf("store: marshal resources for database %q: %w", d.Name, err)
	}
	// An undone delete passes its snapshot's identity, so the database keeps owning its backups.
	instanceID, walRoot := d.InstanceID, d.WALRoot
	if instanceID == "" {
		if instanceID, err = newDatabaseInstanceID(); err != nil {
			return "", fmt.Errorf("store: create desired database %q: %w", d.Name, err)
		}
		walRoot = newWALRoot(d.Name, instanceID)
	}
	res, err := ex.ExecContext(ctx, `
		INSERT INTO desired_databases (name, engine, version, resources, node_id, project_id, existing_volume, volume_resolved, instance_id, wal_root, suspended, created_at, updated_at)
		VALUES (?, ?, ?, ?, '', NULL, ?, 0, ?, ?, ?, COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')), strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		ON CONFLICT (name) DO NOTHING
	`, d.Name, d.Engine, d.Version, string(resourcesJSON), d.ExistingVolume, instanceID, walRoot, d.Suspended, d.CreatedAt)
	if err != nil {
		return "", fmt.Errorf("store: create desired database %q: %w", d.Name, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return "", ErrDatabaseExists
	}
	return instanceID, nil
}

// databaseNameTables are keyed by database name with no foreign key, so nothing else removes their rows.
var databaseNameTables = []string{
	"database_access_settings", "database_access_users", "database_tls_settings", "database_data_imports",
	"database_drill_schedules", "db_upgrade_policies", "database_password_rotation",
}

// forgetDatabaseNameSettings runs before an insert: a new database must not inherit an earlier one's rows.
// It does nothing while the database exists. An undo entry with nothing parked takes the rows first.
func forgetDatabaseNameSettings(ctx context.Context, ex execContexter, name string) error {
	q, ok := ex.(queryExecer)
	if !ok {
		return fmt.Errorf("forget settings of %q: connection cannot query", name)
	}
	var live int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM desired_databases WHERE name = ?`, name).Scan(&live); err != nil {
		return fmt.Errorf("forget settings of %q: %w", name, err)
	}
	if live > 0 {
		return nil
	}
	if err := parkNameRows(ctx, q, name, true); err != nil {
		return err
	}
	return deleteNameRows(ctx, q, name)
}

func newWALRoot(name, instanceID string) string { return name + "/i-" + instanceID }

// WALKeyRoot is the key root of this database's shipped WAL and binlogs.
func (d DesiredDatabase) WALKeyRoot() string {
	if d.WALRoot != "" {
		return d.WALRoot
	}
	return d.Name
}

// liveDatabase returns the database currently holding name, or nil when there is none.
func (db *DB) liveDatabase(ctx context.Context, name string) (*DesiredDatabase, error) {
	d, err := db.GetDesiredDatabase(ctx, name)
	if errors.Is(err, ErrDatabaseNotFound) {
		return nil, nil
	}
	return d, err
}

func newDatabaseInstanceID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate instance id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// OwnsBackup reports whether a backup row belongs to this database instance.
// A row stamped with an instance id must match it. A row from before instance
// ids existed has none, so it matches only when the database was created at or before
// the backup started (a backup cannot predate its database); unparsable times
// are refused.
func (d DesiredDatabase) OwnsBackup(instanceID, startedAt string) bool {
	if instanceID != "" {
		return d.InstanceID != "" && instanceID == d.InstanceID
	}
	created, err1 := time.Parse(time.RFC3339, d.CreatedAt)
	started, err2 := time.Parse(time.RFC3339, startedAt)
	if err1 != nil || err2 != nil {
		return false
	}
	return !started.Before(created)
}

// UpdateDatabaseNode is DesiredDatabase's counterpart to
// UpdateServiceNode. A database with copies only moves by promotion, and one
// being upgraded stays: its snapshot is on the server the upgrade started on.
func (db *DB) UpdateDatabaseNode(ctx context.Context, name, nodeID string) error {
	res, err := db.execGuarded(ctx, `
		UPDATE desired_databases SET node_id = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE name = ? AND (COALESCE(node_id, '') = ? OR (has_writer_fence = 0 AND NOT `+databaseUpgradeOpen+`))
	`, nodeID, name, nodeID, name, name)
	if err != nil {
		return fmt.Errorf("store: update node for database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update node for database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		if _, err := db.GetDesiredDatabase(ctx, name); err != nil {
			return err
		}
		var upgrading bool
		if err := db.QueryRowContext(ctx, `SELECT `+databaseUpgradeOpen, name, name).Scan(&upgrading); err != nil {
			return fmt.Errorf("store: update node for database %q: check upgrades: %w", name, err)
		}
		if upgrading {
			return ErrDatabaseUpgradeActive
		}
		return ErrDatabaseHasCopies
	}
	return nil
}

// UpdateDatabaseProject is DesiredDatabase's counterpart to
// UpdateServiceProject: see that method's own doc comment for why an
// empty projectID is written as SQL NULL, not the empty string node_id
// uses.
func (db *DB) UpdateDatabaseProject(ctx context.Context, name, projectID string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE desired_databases SET project_id = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, sql.NullString{String: projectID, Valid: projectID != ""}, name)
	if err != nil {
		return fmt.Errorf("store: update project for database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update project for database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrDatabaseNotFound
	}
	return nil
}

// UpdateDatabaseSuspended is DesiredDatabase.Suspended's only writer,
// the database counterpart to UpdateServiceSuspended. Unlike that
// method, resuming does not need to clear anything else: a database has
// no EnvDirty-equivalent latch, since nothing about its desired state
// can change while suspended (there is no env editor for a database the
// way there is for an app).
func (db *DB) UpdateDatabaseSuspended(ctx context.Context, name string, suspended bool) error {
	tx, passed, err := db.beginGuarded(ctx)
	if err != nil {
		return fmt.Errorf("store: update suspended for database %q: begin: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setDatabaseSuspended(ctx, tx, name, suspended); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: update suspended for database %q: commit: %w", name, err)
	}
	passed()
	return nil
}

func setDatabaseSuspended(ctx context.Context, tx *sql.Tx, name string, suspended bool) error {
	res, err := tx.ExecContext(ctx, `
		UPDATE desired_databases SET suspended = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, suspended, name)
	if err != nil {
		return fmt.Errorf("store: update suspended for database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update suspended for database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrDatabaseNotFound
	}
	// Any stop but SleepDatabase is a plain stop, which a wake must leave alone.
	if suspended {
		if _, err := tx.ExecContext(ctx, `UPDATE database_sleep SET sleeping = 0, since = '', auto = 0 WHERE name = ? AND sleeping = 1`, name); err != nil {
			return fmt.Errorf("store: end sleep of database %q: %w", name, err)
		}
	}
	return nil
}

// StartDatabaseUnlessUpgrading clears Suspended for everyone but the upgrade runner. The upgrade and
// restore checks are part of the update, so an attempt that opens meanwhile cannot be missed.
func (db *DB) StartDatabaseUnlessUpgrading(ctx context.Context, name string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE desired_databases SET suspended = 0, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE name = ? AND NOT `+databaseUpgradeOpen+` AND NOT `+databaseDataHeld, name, name, name, name)
	if err != nil {
		return fmt.Errorf("store: start database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: start database %q: rows affected: %w", name, err)
	}
	if n > 0 {
		return nil
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM desired_databases WHERE name = ?)`, name).Scan(&exists); err != nil {
		return fmt.Errorf("store: start database %q: %w", name, err)
	}
	if !exists {
		return ErrDatabaseNotFound
	}
	if err := db.databaseHoldError(ctx, name); err != nil {
		return err
	}
	return ErrDatabaseUpgradeActive
}

// SetDatabasePITR turns point-in-time restore on or off for name.
// enabledAt is the caller-supplied "now" (UTC, RFC3339) to record as
// PITREnabledAt when enabled is true; ignored (and the stored value left
// untouched) when enabled is false, so disabling and re-enabling later
// doesn't lose the original enable time a caller might still want for
// display. internal/reconcile/database reads PITREnabled on every
// reconcile pass to decide whether to run this database's container
// with WAL archiving on; internal/api's PITR handlers call this, never
// SaveDesiredDatabase, the same one-writer-per-special-field convention
// NodeID/BackupSchedule/Suspended above already establish.
func (db *DB) SetDatabasePITR(ctx context.Context, name string, enabled bool, enabledAt string) error {
	var res sql.Result
	var err error
	if enabled {
		res, err = db.ExecContext(ctx, `
			UPDATE desired_databases SET pitr_enabled = 1, pitr_enabled_at = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
		`, enabledAt, name)
	} else {
		res, err = db.ExecContext(ctx, `
			UPDATE desired_databases SET pitr_enabled = 0, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
		`, name)
	}
	if err != nil {
		return fmt.Errorf("store: set pitr for database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set pitr for database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrDatabaseNotFound
	}
	return nil
}

// SetDatabaseOplogCapture turns MongoDB oplog capture on (targetID set) or off.
func (db *DB) SetDatabaseOplogCapture(ctx context.Context, name, targetID, enabledAt string, retentionDays int) error {
	res, err := db.ExecContext(ctx, `UPDATE desired_databases SET oplog_target_id = ?, oplog_enabled_at = ?, oplog_retention_days = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, targetID, enabledAt, retentionDays, name)
	if err != nil {
		return fmt.Errorf("store: set oplog capture for database %q: %w", name, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("store: set oplog capture for database %q: rows affected: %w", name, err)
	} else if n == 0 {
		return ErrDatabaseNotFound
	}
	return nil
}

// ErrDatabaseNotFound is returned by GetDesiredDatabase when no database
// has that name.
var ErrDatabaseNotFound = errors.New("store: database not found")

// GetDesiredDatabase returns the desired state for name, or
// ErrDatabaseNotFound if no such database has been saved.
func (db *DB) GetDesiredDatabase(ctx context.Context, name string) (*DesiredDatabase, error) {
	row := db.reader().QueryRowContext(ctx, `
		SELECT `+desiredDatabaseColumns+`
		FROM desired_databases
		WHERE name = ?
	`, name)

	d, err := scanDesiredDatabase(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDatabaseNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get desired database %q: %w", name, err)
	}
	return d, nil
}

// DeleteDesiredDatabase removes a database's desired state, the same
// "not found" sentinel and "does not stop the running container itself"
// gap DeleteDesiredService's own doc comment documents, applied to a
// database instead of a service.
func (db *DB) DeleteDesiredDatabase(ctx context.Context, name string) error {
	// One transaction, so a crash cannot leave copies or a fence behind for the next database of this name.
	tx, passed, err := db.beginGuarded(ctx)
	if err != nil {
		return fmt.Errorf("store: delete desired database %q: begin: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	// The branch guards live in the DELETE itself so no child can appear between a check and the delete.
	res, err := tx.ExecContext(ctx, `
		DELETE FROM desired_databases WHERE name = ?
		  AND NOT EXISTS (SELECT 1 FROM database_branches WHERE parent_name = ? AND `+branchLiveFilter+`)
		  AND NOT EXISTS (SELECT 1 FROM database_branches WHERE database_name = ? AND protected = 1)
		  AND NOT EXISTS (SELECT 1 FROM db_upgrade_runs WHERE database_name = ? AND state NOT IN (?, ?, ?))
		  AND NOT `+majorUpgradeRunning+`
	`, name, name, name, name, DBUpgradeStateSucceeded, DBUpgradeStateReverted, DBUpgradeStateFailed, name)
	if err != nil {
		return fmt.Errorf("store: delete desired database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete desired database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		// Release the single writer connection before the follow up read.
		_ = tx.Rollback()
		if err := db.CheckDatabaseDeletable(ctx, name); err != nil {
			return err
		}
		return ErrDatabaseNotFound
	}
	// Copies, fences, query watches and scheduled SQL must not outlive the name: a new database reusing it would inherit them.
	for _, q := range []string{
		`DELETE FROM database_provision_events WHERE database_name = ?`,
		`DELETE FROM database_copies WHERE database_name = ?`,
		`DELETE FROM database_fences WHERE database_name = ?`,
		`DELETE FROM database_query_watches WHERE database_name = ?`,
		`DELETE FROM database_sql_schedules WHERE database_name = ?`,
		`DELETE FROM database_redis_acl WHERE database_name = ?`,
		`DELETE FROM database_schema_state WHERE database_name = ?`,
		`DELETE FROM database_schema_changes WHERE database_name = ?`,
		`UPDATE pitr_restore_history SET held_volume = '', safety_volume = '' WHERE database_name = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, name); err != nil {
			return fmt.Errorf("store: delete desired database %q: cleanup: %w", name, err)
		}
	}
	if err := forgetProjectGroupMember(ctx, tx, ProjectGroupKindDatabase, name); err != nil {
		return fmt.Errorf("store: delete desired database %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete desired database %q: commit: %w", name, err)
	}
	passed()
	return nil
}

// ListDesiredDatabases returns every saved database, ordered by name.
func (db *DB) ListDesiredDatabases(ctx context.Context) ([]DesiredDatabase, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+desiredDatabaseColumns+`
		FROM desired_databases
		ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list desired databases: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []DesiredDatabase
	for rows.Next() {
		d, err := scanDesiredDatabase(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan desired database row: %w", err)
		}
		out = append(out, *d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate desired database rows: %w", err)
	}
	return out, nil
}

// ListDesiredDatabasesByNode returns every saved database currently
// placed on nodeID, ordered by name. The database-kind counterpart to
// ListDesiredServicesByNode, same drain/delete-guard
// callers.
func (db *DB) ListDesiredDatabasesByNode(ctx context.Context, nodeID string) ([]DesiredDatabase, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+desiredDatabaseColumns+`
		FROM desired_databases
		WHERE node_id = ?
		ORDER BY name
	`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("store: list desired databases for node %q: %w", nodeID, err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []DesiredDatabase
	for rows.Next() {
		d, err := scanDesiredDatabase(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan desired database row: %w", err)
		}
		out = append(out, *d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate desired database rows: %w", err)
	}
	return out, nil
}

// ListDesiredDatabasesByProject returns every saved database filed under
// projectID, ordered by name, the project-kind counterpart to
// ListDesiredDatabasesByNode. Used by handleStopProject/handleStartProject
// (internal/api/project_stop_start.go) to find every database in a
// project without listing every database.
func (db *DB) ListDesiredDatabasesByProject(ctx context.Context, projectID string) ([]DesiredDatabase, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+desiredDatabaseColumns+`
		FROM desired_databases
		WHERE project_id = ?
		ORDER BY name
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list desired databases for project %q: %w", projectID, err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []DesiredDatabase
	for rows.Next() {
		d, err := scanDesiredDatabase(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan desired database row: %w", err)
		}
		out = append(out, *d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate desired database rows: %w", err)
	}
	return out, nil
}

// SetDatabaseBackupSchedule is DesiredDatabase's counterpart to
// UpdateDatabaseNode/UpdateDatabaseProject: a scheduled backup's config
// is set through its own endpoint and its own method, the same
// separation-from-ordinary-desired-state-saves those two already
// establish, rather than folding it into SaveDesiredDatabase's own
// whole-record replace. Passing targetID="" and schedule="" (the
// DELETE /api/v1/databases/{name}/backup-schedule path, retain also
// forced to 0 by the caller in that case) clears scheduled backups for
// name entirely: internal/backup.Scheduler's own ListScheduledDatabases
// query treats an empty schedule exactly like it was never configured,
// so this is a real "unset," not a sentinel every future caller has to
// remember to special-case.
func (db *DB) SetDatabaseBackupSchedule(ctx context.Context, name, targetID, schedule string, retain, retainDays int) error {
	res, err := db.ExecContext(ctx, `
		UPDATE desired_databases
		SET backup_target_id = ?, backup_schedule = ?, backup_retain = ?, backup_retain_days = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE name = ?
	`, sql.NullString{String: targetID, Valid: targetID != ""}, schedule, retain, retainDays, name)
	if err != nil {
		return fmt.Errorf("store: set backup schedule for database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set backup schedule for database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrDatabaseNotFound
	}
	return nil
}

// SetDatabaseBaseBackupSchedule sets the independent base backup cron and
// target for name; an empty schedule returns to base backups after each dump.
func (db *DB) SetDatabaseBaseBackupSchedule(ctx context.Context, name, schedule, targetID string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE desired_databases
		SET base_backup_schedule = ?, base_backup_target_id = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE name = ?
	`, schedule, targetID, name)
	if err != nil {
		return fmt.Errorf("store: set base backup schedule for database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set base backup schedule for database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrDatabaseNotFound
	}
	return nil
}

// ListBaseBackupScheduledDatabases returns PITR-enabled databases with their
// own base backup schedule and a usable target, ordered by name.
func (db *DB) ListBaseBackupScheduledDatabases(ctx context.Context) ([]DesiredDatabase, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+desiredDatabaseColumns+`
		FROM desired_databases
		WHERE pitr_enabled = 1 AND base_backup_schedule != ''
		AND (base_backup_target_id != '' OR backup_target_id IS NOT NULL)
		AND name NOT IN (`+pendingDatabaseNamesSQL+`)
		AND name NOT IN (`+unfinishedMaskedNamesSQL+`)
		ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list base backup scheduled databases: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []DesiredDatabase
	for rows.Next() {
		d, err := scanDesiredDatabase(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan base backup scheduled row: %w", err)
		}
		out = append(out, *d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate base backup scheduled rows: %w", err)
	}
	return out, nil
}

// PublicPortRangeStart and PublicPortRangeEnd bound the host ports
// auto-assigned by SetDatabasePublicAccess when the caller doesn't
// request a specific one. Chosen clear of every port this control plane
// already binds itself (cmd/levelrail's defaultHTTPAddr ":8080",
// defaultAgentAddr ":9443") and of Caddy's 80/443, so an auto-assigned
// database port can never collide with the control plane's own
// listeners.
const (
	PublicPortRangeStart = 20000
	PublicPortRangeEnd   = 20999
)

// ErrPublicPortInUse is returned by SetDatabasePublicAccess when an
// explicitly requested port is already assigned to a different
// database. The unique index migrations/0026 adds on public_port is the
// hard backstop; this is the friendly error path that avoids ever
// reaching it in the normal case.
var ErrPublicPortInUse = errors.New("store: public port already in use by another database")

// ErrPublicPortRangeExhausted is returned by SetDatabasePublicAccess
// when auto-assignment finds no free port left in
// [PublicPortRangeStart, PublicPortRangeEnd].
var ErrPublicPortRangeExhausted = errors.New("store: no free public port available")

// SetDatabasePublicAccess is DesiredDatabase's counterpart to
// SetDatabaseBackupSchedule: its own endpoint
// (PUT/DELETE /api/v1/databases/{name}/public-access), its own store.
func (db *DB) SetDatabasePublicAccess(ctx context.Context, name string, enabled bool, requestedPort int, requestedBindAddress string) (int, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: set public access for database %q: begin transaction: %w", name, err)
	}
	defer func() {
		_ = tx.Rollback() // no-op if Commit already succeeded
	}()

	port := 0
	bindAddress := ""
	if enabled {
		port, err = claimPublicPort(ctx, tx, name, requestedPort)
		if err != nil {
			return 0, fmt.Errorf("store: set public access for database %q: %w", name, err)
		}
		bindAddress = requestedBindAddress
		if bindAddress == "" {
			bindAddress = DefaultBindAddress
		}
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE desired_databases
		SET publicly_accessible = ?, public_port = ?, public_bind_address = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE name = ?
	`, enabled, sql.NullInt64{Int64: int64(port), Valid: enabled}, sql.NullString{String: bindAddress, Valid: enabled}, name)
	if err != nil {
		return 0, fmt.Errorf("store: set public access for database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: set public access for database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return 0, ErrDatabaseNotFound
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: set public access for database %q: commit: %w", name, err)
	}
	return port, nil
}

// claimPublicPort resolves the port SetDatabasePublicAccess should write
// for name: requestedPort as-is once confirmed free, or the lowest free
// port in the configured range when requestedPort is 0. name is excluded
// from the "already in use" check so re-enabling with the same port (or
// re-saving) never conflicts with a database's own prior claim.
func claimPublicPort(ctx context.Context, tx *sql.Tx, name string, requestedPort int) (int, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT public_port FROM desired_databases WHERE public_port IS NOT NULL AND name != ?
	`, name)
	if err != nil {
		return 0, fmt.Errorf("list claimed public ports: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	taken := make(map[int]bool)
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return 0, fmt.Errorf("scan claimed public port: %w", err)
		}
		taken[p] = true
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("iterate claimed public ports: %w", err)
	}

	if requestedPort != 0 {
		if taken[requestedPort] {
			return 0, ErrPublicPortInUse
		}
		return requestedPort, nil
	}

	for p := PublicPortRangeStart; p <= PublicPortRangeEnd; p++ {
		if !taken[p] {
			return p, nil
		}
	}
	return 0, ErrPublicPortRangeExhausted
}

// ListScheduledDatabases returns every database with both a non-empty
// backup_schedule and a resolved backup_target_id, ordered by name. The
// two are deliberately required together, not backup_schedule alone: a
// schedule whose backup_targets row was since deleted
// (migrations/0023's own ON DELETE SET NULL) can never actually run, and
// requiring both here means internal/backup.Scheduler.Tick never has to
// special-case that half-configured state itself, on every tick, for the
// lifetime of the process. Re-derived fresh on every call, the same
// "never cache, re-derive every pass" principle dynamicSource
// (cmd/levelrail/main.go) already applies to which databases exist at
// all.
func (db *DB) ListScheduledDatabases(ctx context.Context) ([]DesiredDatabase, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+desiredDatabaseColumns+`
		FROM desired_databases
		WHERE backup_schedule != '' AND backup_target_id IS NOT NULL AND backup_paused = 0
		AND name NOT IN (`+pendingDatabaseNamesSQL+`)
		AND name NOT IN (`+unfinishedMaskedNamesSQL+`)
		ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list scheduled databases: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []DesiredDatabase
	for rows.Next() {
		d, err := scanDesiredDatabase(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan scheduled database row: %w", err)
		}
		out = append(out, *d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate scheduled database rows: %w", err)
	}
	return out, nil
}

// desiredDatabaseColumns is the column list every desired_databases
// SELECT uses (GetDesiredDatabase, ListDesiredDatabases,
// ListDesiredDatabasesByNode, ListDesiredDatabasesByProject,
// ListScheduledDatabases), the database-kind counterpart to
// desiredServiceColumns in service.go.
const desiredDatabaseColumns = "name, engine, version, instance_id, created_at, updated_at, wal_root, node_id, project_id, backup_target_id, backup_schedule, backup_retain, backup_retain_days, publicly_accessible, public_port, public_bind_address, resources, suspended, pitr_enabled, pitr_enabled_at, existing_volume, volume_resolved, pooler_enabled, pooler_pool_size, pooler_max_client_conn, base_backup_schedule, base_backup_target_id, backup_paused, engine_params, backup_skipped_at, backup_skip_reason, has_writer_fence, oplog_target_id, oplog_enabled_at, oplog_retention_days, backup_timezone"

// scanDesiredDatabase reads the column shape desiredDatabaseColumns
// selects, via either row.Scan or rows.Scan (same signature), so the
// nullable-column handling exists exactly once. Mirrors
// scanDesiredService's shape in service.go, this package's own
// precedent for the identical problem.
func scanDesiredDatabase(scan func(dest ...any) error) (*DesiredDatabase, error) {
	var (
		d                         DesiredDatabase
		projectID, backupTargetID sql.NullString
		publiclyAccessible        bool
		publicPort                sql.NullInt64
		publicBindAddress         sql.NullString
		resourcesJSON             string
		suspended                 bool
		pitrEnabled               bool
		engineParamsJSON          string
	)
	if err := scan(&d.Name, &d.Engine, &d.Version, &d.InstanceID, &d.CreatedAt, &d.UpdatedAt, &d.WALRoot, &d.NodeID, &projectID, &backupTargetID, &d.BackupSchedule, &d.BackupRetain, &d.BackupRetainDays, &publiclyAccessible, &publicPort, &publicBindAddress, &resourcesJSON, &suspended, &pitrEnabled, &d.PITREnabledAt, &d.ExistingVolume, &d.VolumeResolved, &d.PoolerEnabled, &d.PoolerPoolSize, &d.PoolerMaxClientConn, &d.BaseBackupSchedule, &d.BaseBackupTargetID, &d.BackupPaused, &engineParamsJSON, &d.BackupSkippedAt, &d.BackupSkipReason, &d.HasWriterFence, &d.OplogTargetID, &d.OplogEnabledAt, &d.OplogRetentionDays, &d.BackupTimezone); err != nil {
		return nil, err
	}
	d.Suspended = suspended
	d.PITREnabled = pitrEnabled
	d.ProjectID = projectID.String
	d.BackupTargetID = backupTargetID.String
	d.PubliclyAccessible = publiclyAccessible
	d.PublicPort = int(publicPort.Int64)
	d.PublicBindAddress = publicBindAddress.String
	if resourcesJSON != "null" {
		if err := json.Unmarshal([]byte(resourcesJSON), &d.Resources); err != nil {
			return nil, fmt.Errorf("unmarshal resources: %w", err)
		}
	}
	d.EngineParams = newEngineParamSet(decodeEngineParams(engineParamsJSON))
	return &d, nil
}

// SetDatabaseBackupPaused pauses or resumes the scheduled backup without touching its config.
func (db *DB) SetDatabaseBackupPaused(ctx context.Context, name string, paused bool) error {
	res, err := db.ExecContext(ctx, `UPDATE desired_databases SET backup_paused = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, paused, name)
	if err != nil {
		return fmt.Errorf("store: set backup paused for database %q: %w", name, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("store: set backup paused for database %q: rows affected: %w", name, err)
	} else if n == 0 {
		return ErrDatabaseNotFound
	}
	return nil
}
