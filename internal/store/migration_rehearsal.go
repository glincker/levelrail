package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// Migration rehearsal states. Copying and running are unfinished; error means the command
// never gave a result, failed means it ran and exited with an error or ran out of time.
const (
	MigrationRehearsalCopying = "copying"
	MigrationRehearsalRunning = "running"
	MigrationRehearsalPassed  = "passed"
	MigrationRehearsalFailed  = "failed"
	MigrationRehearsalError   = "error"
)

// ErrMigrationRehearsalNotFound is returned when the app has no such rehearsal.
var ErrMigrationRehearsalNotFound = errors.New("store: migration rehearsal not found")

// MigrationRehearsal is one run of a migration command against a temporary database copy.
type MigrationRehearsal struct {
	ID            string
	AppName       string
	DatabaseName  string
	BranchName    string
	CopyMode      string
	Image         string
	Command       string
	CommandSource string
	Status        string
	Reason        string
	ExitCode      *int
	DurationMS    int64
	Output        string
	SchemaDiff    string
	CreatedBy     string
	CreatedAt     string
	FinishedAt    string
	// BackupID is set for a run on a restored backup, and BackupStartedAt tells how old its data is.
	BackupID        string
	BackupStartedAt string
	// Health is what the booted release answered.
	Health string
}

const migrationRehearsalColumns = `id, app_name, database_name, branch_name, copy_mode, image, command, command_source,
	status, reason, exit_code, duration_ms, output, schema_diff, created_by, created_at, finished_at,
	backup_id, backup_started_at, health`

// CreateMigrationRehearsal stores a new run and drops the oldest finished runs of the app past keep.
func (db *DB) CreateMigrationRehearsal(ctx context.Context, m MigrationRehearsal, keep int) error {
	m.Command = secretmask.Mask(m.Command)
	if _, err := db.ExecContext(ctx, `INSERT INTO migration_rehearsals (`+migrationRehearsalColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.AppName, m.DatabaseName, m.BranchName, m.CopyMode, m.Image, m.Command, m.CommandSource,
		m.Status, m.Reason, m.ExitCode, m.DurationMS, m.Output, m.SchemaDiff, m.CreatedBy, m.CreatedAt, m.FinishedAt,
		m.BackupID, m.BackupStartedAt, m.Health); err != nil {
		return fmt.Errorf("store: create migration rehearsal for %q: %w", m.AppName, err)
	}
	if keep <= 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM migration_rehearsals WHERE app_name = ? AND finished_at <> '' AND id NOT IN (
		SELECT id FROM migration_rehearsals WHERE app_name = ? ORDER BY created_at DESC, id DESC LIMIT ?)`, m.AppName, m.AppName, keep); err != nil {
		return fmt.Errorf("store: prune migration rehearsals of %q: %w", m.AppName, err)
	}
	return nil
}

// UpdateMigrationRehearsal writes the result fields of an unfinished run; a finished one is never changed.
func (db *DB) UpdateMigrationRehearsal(ctx context.Context, m MigrationRehearsal) error {
	m.Command = secretmask.Mask(m.Command)
	res, err := db.ExecContext(ctx, `UPDATE migration_rehearsals
		SET command = ?, status = ?, reason = ?, exit_code = ?, duration_ms = ?, output = ?, schema_diff = ?, finished_at = ?, health = ?
		WHERE id = ? AND finished_at = ''`,
		m.Command, m.Status, m.Reason, m.ExitCode, m.DurationMS, m.Output, m.SchemaDiff, m.FinishedAt, m.Health, m.ID)
	if err != nil {
		return fmt.Errorf("store: update migration rehearsal %q: %w", m.ID, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrMigrationRehearsalNotFound
	}
	return nil
}

// GetMigrationRehearsal loads one run of one app.
func (db *DB) GetMigrationRehearsal(ctx context.Context, app, id string) (MigrationRehearsal, error) {
	rows, err := db.queryMigrationRehearsals(ctx, `WHERE app_name = ? AND id = ?`, app, id)
	if err != nil {
		return MigrationRehearsal{}, err
	}
	if len(rows) == 0 {
		return MigrationRehearsal{}, ErrMigrationRehearsalNotFound
	}
	return rows[0], nil
}

// ListMigrationRehearsals returns the runs of one app, newest first.
func (db *DB) ListMigrationRehearsals(ctx context.Context, app string) ([]MigrationRehearsal, error) {
	return db.queryMigrationRehearsals(ctx, `WHERE app_name = ? ORDER BY created_at DESC, id DESC`, app)
}

// ListUnfinishedMigrationRehearsals returns runs a stopped control plane left behind.
func (db *DB) ListUnfinishedMigrationRehearsals(ctx context.Context) ([]MigrationRehearsal, error) {
	return db.queryMigrationRehearsals(ctx, `WHERE finished_at = '' ORDER BY created_at`)
}

func (db *DB) queryMigrationRehearsals(ctx context.Context, where string, args ...any) ([]MigrationRehearsal, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+migrationRehearsalColumns+` FROM migration_rehearsals `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list migration rehearsals: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []MigrationRehearsal
	for rows.Next() {
		var m MigrationRehearsal
		var exit sql.NullInt64
		if err := rows.Scan(&m.ID, &m.AppName, &m.DatabaseName, &m.BranchName, &m.CopyMode, &m.Image, &m.Command, &m.CommandSource,
			&m.Status, &m.Reason, &exit, &m.DurationMS, &m.Output, &m.SchemaDiff, &m.CreatedBy, &m.CreatedAt, &m.FinishedAt,
			&m.BackupID, &m.BackupStartedAt, &m.Health); err != nil {
			return nil, fmt.Errorf("store: scan migration rehearsal: %w", err)
		}
		if exit.Valid {
			code := int(exit.Int64)
			m.ExitCode = &code
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list migration rehearsals: %w", err)
	}
	return out, nil
}

// MigrationRehearsalTime formats a timestamp so that text order is time order.
func MigrationRehearsalTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// CheckAppImage runs the desired image guard without saving, for a container that starts an
// image outside a deploy.
func (db *DB) CheckAppImage(ctx context.Context, app, image string) error {
	return db.checkDesiredImage(ctx, DesiredService{Name: app, Image: image})
}
