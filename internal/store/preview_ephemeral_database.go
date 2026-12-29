package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const previewEphemeralDatabaseIDPrefix = "pedb_"

// NewPreviewEphemeralDatabaseID mints a random ephemeral database
// tracking row ID, the same scheme NewPreviewEnvironmentID already
// establishes for its own webhook-minted identifier.
func NewPreviewEphemeralDatabaseID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("store: generate preview ephemeral database id: %w", err)
	}
	return previewEphemeralDatabaseIDPrefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

// Preview ephemeral database statuses (migrations/0092_preview_ephemeral_databases.sql).
// Provisioned is the only state this row is ever saved in; TeardownFailed
// is set in place, never SaveDesiredDatabase, so a retry can find exactly
// which ones are still owed a teardown.
const (
	PreviewEphemeralDatabaseStatusProvisioned    = "provisioned"
	PreviewEphemeralDatabaseStatusTeardownFailed = "teardown_failed"
	PreviewEphemeralDatabaseStatusSeedFailed     = "seed_failed"
)

// ErrPreviewEphemeralDatabaseNotFound is returned by
// GetPreviewEphemeralDatabaseByPreviewAndKey when no row matches.
var ErrPreviewEphemeralDatabaseNotFound = errors.New("store: preview ephemeral database not found")

// PreviewEphemeralDatabase links a PreviewEnvironment to one
// database.Controller-managed DesiredDatabase provisioned just for it:
// one row per (PreviewEnvironmentID, SourceKey), SourceKey being the
// app.yaml databases: key (spec.Database.EphemeralInPreviews) this
// instance stands in for. DatabaseName is a desired_databases.name this
// row's own container reconciles against through the exact same
// dynamicSource/database.Controller path every other managed database
// uses; this table adds no reconciliation logic of its own, only the
// linkage a preview's teardown needs to find and remove it.
type PreviewEphemeralDatabase struct {
	ID                   string
	PreviewEnvironmentID string
	DatabaseName         string
	SourceKey            string
	Engine               string
	Version              string
	Status               string
	StatusReason         string
	CreatedAt            string
	UpdatedAt            string
	// InstanceID and Strategy are set only for databases a branch deploy owns.
	InstanceID string
	Strategy   string
}

const (
	branchDeployIDPrefix         = "brd_"
	branchDeployDatabaseIDPrefix = "brdb_"
)

// IsBranchDeployID reports whether an ephemeral database owner is a branch deploy, not a pull request preview.
func IsBranchDeployID(id string) bool { return strings.HasPrefix(id, branchDeployIDPrefix) }

// NewBranchDeployDatabaseID mints the ID of a branch deploy's database row.
func NewBranchDeployDatabaseID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("store: generate branch deploy database id: %w", err)
	}
	return branchDeployDatabaseIDPrefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

// ephemeralDatabaseTable picks the table by minted ID prefix, so previews and
// branch deploys share one provisioning and teardown path.
func ephemeralDatabaseTable(id string) (table, ownerColumn, extraColumns string) {
	if IsBranchDeployID(id) || strings.HasPrefix(id, branchDeployDatabaseIDPrefix) {
		return "branch_deploy_databases", "branch_deploy_id", "instance_id, strategy"
	}
	return "preview_ephemeral_databases", "preview_environment_id", "'', ''"
}

// CreateBranchDeployDatabase creates the managed database and its ownership row
// together. It fails with ErrDatabaseExists when the name is taken, so a branch
// deploy can never adopt, and later remove, a database it did not create.
func (db *DB) CreateBranchDeployDatabase(ctx context.Context, p PreviewEphemeralDatabase) (PreviewEphemeralDatabase, error) {
	if err := db.checkNewDatabaseName(ctx, p.DatabaseName); err != nil {
		return p, err
	}
	if err := db.checkNewNameKind(ctx, p.DatabaseName, NameKindDatabase); err != nil {
		return p, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return p, fmt.Errorf("store: create branch deploy database %q: %w", p.DatabaseName, err)
	}
	defer func() { _ = tx.Rollback() }()
	p.InstanceID, err = insertDesiredDatabase(ctx, tx, DesiredDatabase{Name: p.DatabaseName, Engine: p.Engine, Version: p.Version})
	if err != nil {
		return p, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO branch_deploy_databases
			(id, branch_deploy_id, database_name, source_key, engine, version, status, status_reason, created_at, updated_at, instance_id, strategy)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?)
	`, p.ID, p.PreviewEnvironmentID, p.DatabaseName, p.SourceKey, p.Engine, p.Version, p.Status, p.CreatedAt, p.UpdatedAt, p.InstanceID, p.Strategy); err != nil {
		return p, fmt.Errorf("store: save branch deploy database %q: %w", p.DatabaseName, err)
	}
	if err := tx.Commit(); err != nil {
		return p, fmt.Errorf("store: create branch deploy database %q: %w", p.DatabaseName, err)
	}
	return p, nil
}

// SavePreviewEphemeralDatabase inserts a new tracking row. Insert-only:
// callers look the row up first (GetPreviewEphemeralDatabaseByPreviewAndKey)
// and only call this on a genuine miss, the same idempotent-creation
// shape deployPreviewEnvironment already uses for preview_environments
// itself, so a PR synchronize event that re-runs provisioning never
// mints a second row for the same (preview, source key) pair.
func (db *DB) SavePreviewEphemeralDatabase(ctx context.Context, p PreviewEphemeralDatabase) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO preview_ephemeral_databases
			(id, preview_environment_id, database_name, source_key, engine, version, status, status_reason, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, p.ID, p.PreviewEnvironmentID, p.DatabaseName, p.SourceKey, p.Engine, p.Version, p.Status,
		sql.NullString{String: p.StatusReason, Valid: p.StatusReason != ""},
		p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: save preview ephemeral database %q: %w", p.ID, err)
	}
	return nil
}

// GetPreviewEphemeralDatabaseByPreviewAndKey returns the ephemeral
// database tracking row for (previewEnvironmentID, sourceKey), or
// ErrPreviewEphemeralDatabaseNotFound: provisioning's own idempotency
// check, matching the table's own unique index.
func (db *DB) GetPreviewEphemeralDatabaseByPreviewAndKey(ctx context.Context, previewEnvironmentID, sourceKey string) (*PreviewEphemeralDatabase, error) {
	table, owner, extra := ephemeralDatabaseTable(previewEnvironmentID)
	row := db.QueryRowContext(ctx, `
		SELECT id, `+owner+previewEphemeralDatabaseColumns+extra+`
		FROM `+table+` WHERE `+owner+` = ? AND source_key = ?
	`, previewEnvironmentID, sourceKey)
	p, err := scanPreviewEphemeralDatabase(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPreviewEphemeralDatabaseNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get preview ephemeral database for %q key %q: %w", previewEnvironmentID, sourceKey, err)
	}
	return p, nil
}

// ListPreviewEphemeralDatabasesByPreview returns every ephemeral database
// tracking row for previewEnvironmentID, for the API's own status
// surface and for teardown to find everything it owns.
func (db *DB) ListPreviewEphemeralDatabasesByPreview(ctx context.Context, previewEnvironmentID string) ([]PreviewEphemeralDatabase, error) {
	table, owner, extra := ephemeralDatabaseTable(previewEnvironmentID)
	rows, err := db.reader().QueryContext(ctx, `
		SELECT id, `+owner+previewEphemeralDatabaseColumns+extra+`
		FROM `+table+` WHERE `+owner+` = ? ORDER BY source_key ASC
	`, previewEnvironmentID)
	if err != nil {
		return nil, fmt.Errorf("store: list preview ephemeral databases for %q: %w", previewEnvironmentID, err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []PreviewEphemeralDatabase
	for rows.Next() {
		p, err := scanPreviewEphemeralDatabase(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan preview ephemeral database row: %w", err)
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate preview ephemeral database rows: %w", err)
	}
	return out, nil
}

// ListOwnedEphemeralDatabaseNames returns, in one query, the database names owned by any
// existing preview environment or branch deploy.
func (db *DB) ListOwnedEphemeralDatabaseNames(ctx context.Context) ([]string, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT database_name FROM preview_ephemeral_databases
		WHERE preview_environment_id IN (SELECT id FROM preview_environments)
		UNION
		SELECT database_name FROM branch_deploy_databases
		WHERE branch_deploy_id IN (SELECT id FROM branch_deploys)
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list ephemeral database names: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: scan ephemeral database name: %w", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate ephemeral database names: %w", err)
	}
	return out, nil
}

// UpdatePreviewEphemeralDatabaseStatus sets id's status/status_reason in
// place, the same "record why, keep the row for a retry" shape
// finishPreviewFailed already establishes for preview_environments
// itself. Returns ErrPreviewEphemeralDatabaseNotFound if id doesn't
// exist.
func (db *DB) UpdatePreviewEphemeralDatabaseStatus(ctx context.Context, id, status, statusReason, updatedAt string) error {
	table, _, _ := ephemeralDatabaseTable(id)
	res, err := db.ExecContext(ctx, `
		UPDATE `+table+` SET status = ?, status_reason = ?, updated_at = ?
		WHERE id = ?
	`, status, sql.NullString{String: statusReason, Valid: statusReason != ""}, updatedAt, id)
	if err != nil {
		return fmt.Errorf("store: update preview ephemeral database status %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update preview ephemeral database status %q: rows affected: %w", id, err)
	}
	if n == 0 {
		return ErrPreviewEphemeralDatabaseNotFound
	}
	return nil
}

// DeletePreviewEphemeralDatabase removes a tracking row once its
// database has actually been torn down; returns
// ErrPreviewEphemeralDatabaseNotFound if id doesn't exist.
func (db *DB) DeletePreviewEphemeralDatabase(ctx context.Context, id string) error {
	table, _, _ := ephemeralDatabaseTable(id)
	res, err := db.ExecContext(ctx, `DELETE FROM `+table+` WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete preview ephemeral database %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete preview ephemeral database %q: rows affected: %w", id, err)
	}
	if n == 0 {
		return ErrPreviewEphemeralDatabaseNotFound
	}
	return nil
}

const previewEphemeralDatabaseColumns = ", database_name, source_key, engine, version, status, status_reason, created_at, updated_at, "

func scanPreviewEphemeralDatabase(scan func(dest ...any) error) (*PreviewEphemeralDatabase, error) {
	var (
		p            PreviewEphemeralDatabase
		statusReason sql.NullString
	)
	if err := scan(&p.ID, &p.PreviewEnvironmentID, &p.DatabaseName, &p.SourceKey, &p.Engine, &p.Version, &p.Status, &statusReason, &p.CreatedAt, &p.UpdatedAt, &p.InstanceID, &p.Strategy); err != nil {
		return nil, err
	}
	p.StatusReason = statusReason.String
	return &p, nil
}
