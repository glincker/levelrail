package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"
)

// previewEnvironmentIDPrefix mirrors deployAttemptIDPrefix's own
// scheme (deploy_attempt.go): a short, greppable prefix on an otherwise
// opaque random ID.
const previewEnvironmentIDPrefix = "prev_"

// NewPreviewEnvironmentID mints a random preview environment ID, the
// same fixed-length crypto/rand-plus-base64 scheme NewDeployAttemptID
// already establishes for an analogous webhook-minted identifier.
func NewPreviewEnvironmentID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("store: generate preview environment id: %w", err)
	}
	return previewEnvironmentIDPrefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

// Preview environment statuses (migrations/0064_preview_environments.sql).
// Deploying is the initial state a webhook-triggered create/update
// writes before the build even starts; Active means the preview is
// reachable (with or without its intended domain, see StatusReason);
// Failed means the deploy itself never produced a running preview.
const (
	PreviewStatusDeploying = "deploying"
	PreviewStatusActive    = "active"
	PreviewStatusFailed    = "failed"
	// PreviewStatusAwaitingApproval marks a fork pull request held back
	// until an operator approves it; nothing is deployed in this state.
	PreviewStatusAwaitingApproval = "awaiting_approval"
	// PreviewStatusLimitReached marks a pull request rejected because the
	// preview cap was full and the app's policy is to reject.
	PreviewStatusLimitReached = "limit_reached"
	// PreviewStatusRemoving is saved before a teardown deletes anything and
	// kept until every part is gone, so the sweep can finish an interrupted one.
	PreviewStatusRemoving = "removing"
)

// Occupies reports whether a preview in this status holds a concurrency slot.
// A failed preview runs nothing, so it does not.
func (p PreviewEnvironment) Occupies() bool {
	return p.Status == PreviewStatusDeploying || p.Status == PreviewStatusActive
}

// ErrPreviewEnvironmentNotFound is returned by GetPreviewEnvironment and
// GetPreviewEnvironmentByAppAndPR when no row matches.
var ErrPreviewEnvironmentNotFound = errors.New("store: preview environment not found")

// PreviewEnvironment is one pull request's preview deployment
// (migrations/0064_preview_environments.sql): a store.App/DesiredService
// named PreviewAppID, deployed from Branch at HeadSHA, optionally tagged
// with EnvironmentID and reachable at Domain.
type PreviewEnvironment struct {
	ID           string
	AppName      string
	PRNumber     int
	PreviewAppID string
	// EnvironmentID is the shared Preview-tier store.Environment this
	// preview is tagged with, empty when tagging failed or hasn't run
	// yet; see internal/api's ensurePreviewEnvironmentTier.
	EnvironmentID string
	Branch        string
	HeadSHA       string
	// Domain is empty when no base domain is configured, or when a
	// domain collision forced this preview to deploy without one (see
	// StatusReason for that case).
	Domain string
	Status string
	// StatusReason explains a non-obvious Status, e.g. a domain
	// collision that left the preview Active but domain-less, or a
	// build failure's own error message when Status is Failed. Empty for
	// the ordinary success case.
	StatusReason string
	CreatedAt    string
	UpdatedAt    string
	// CommentID is the provider ID of the single status comment kept on the
	// pull request, 0 until one has been posted.
	CommentID int64
	// IsFork records that the pull request's head repository differs from
	// its base repository; HeadRepo is that head repository's full name.
	IsFork   bool
	HeadRepo string
	// ExtendedUntil is an operator-granted expiry (RFC3339Nano UTC) that
	// outlives the TTL; empty when never extended.
	ExtendedUntil string
}

// SavePreviewEnvironment inserts a new preview environment row.
// Insert-only: a fresh (app_name, pr_number) pair always mints a new ID,
// see UpdatePreviewEnvironment for the redeploy-on-synchronize path.
func (db *DB) SavePreviewEnvironment(ctx context.Context, p PreviewEnvironment) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO preview_environments
			(id, app_name, pr_number, preview_app_id, environment_id, branch, head_sha, domain, status, status_reason, created_at, updated_at, is_fork, head_repo)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, p.ID, p.AppName, p.PRNumber, p.PreviewAppID,
		sql.NullString{String: p.EnvironmentID, Valid: p.EnvironmentID != ""},
		p.Branch, p.HeadSHA,
		sql.NullString{String: p.Domain, Valid: p.Domain != ""},
		p.Status,
		sql.NullString{String: p.StatusReason, Valid: p.StatusReason != ""},
		p.CreatedAt, p.UpdatedAt, boolToInt(p.IsFork), p.HeadRepo)
	if err != nil {
		return fmt.Errorf("store: save preview environment %q: %w", p.ID, err)
	}
	return nil
}

// UpdatePreviewEnvironment replaces an existing preview environment row
// in full, keyed by ID: a synchronize push (new commits on the same PR)
// or a status transition (deploying -> active/failed) both rewrite the
// whole record, the same "no partial update" convention
// UpdateIngressSettings already establishes for a similarly small
// record.
func (db *DB) UpdatePreviewEnvironment(ctx context.Context, p PreviewEnvironment) error {
	res, err := db.ExecContext(ctx, `
		UPDATE preview_environments SET
			branch = ?, head_sha = ?, environment_id = ?, domain = ?, status = ?, status_reason = ?, updated_at = ?, is_fork = ?, head_repo = ?
		WHERE id = ?
	`, p.Branch, p.HeadSHA,
		sql.NullString{String: p.EnvironmentID, Valid: p.EnvironmentID != ""},
		sql.NullString{String: p.Domain, Valid: p.Domain != ""},
		p.Status,
		sql.NullString{String: p.StatusReason, Valid: p.StatusReason != ""},
		p.UpdatedAt, boolToInt(p.IsFork), p.HeadRepo, p.ID)
	if err != nil {
		return fmt.Errorf("store: update preview environment %q: %w", p.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update preview environment %q: rows affected: %w", p.ID, err)
	}
	if n == 0 {
		return ErrPreviewEnvironmentNotFound
	}
	return nil
}

// GetPreviewEnvironmentByAppAndPR returns the preview environment for
// (appName, prNumber), or ErrPreviewEnvironmentNotFound: the lookup a
// synchronize or closed pull request webhook event uses to find the
// preview it already owns, matching the table's own unique index.
func (db *DB) GetPreviewEnvironmentByAppAndPR(ctx context.Context, appName string, prNumber int) (*PreviewEnvironment, error) {
	row := db.QueryRowContext(ctx, `
		SELECT `+previewEnvironmentColumns+`
		FROM preview_environments WHERE app_name = ? AND pr_number = ?
	`, appName, prNumber)
	p, err := scanPreviewEnvironment(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPreviewEnvironmentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get preview environment for %q pr %d: %w", appName, prNumber, err)
	}
	return p, nil
}

// ListPreviewEnvironmentsByApp returns every preview environment for
// appName, newest first: GET /api/v1/apps/{name}/previews's read path.
func (db *DB) ListPreviewEnvironmentsByApp(ctx context.Context, appName string) ([]PreviewEnvironment, error) {
	return db.ListPreviewEnvironmentsByAppPage(ctx, appName, -1, 0)
}

// CountPreviewEnvironmentsByApp returns how many preview environments appName has, for X-Total-Count.
func (db *DB) CountPreviewEnvironmentsByApp(ctx context.Context, appName string) (int, error) {
	return db.countRows(ctx, `SELECT COUNT(*) FROM preview_environments WHERE app_name = ?`, appName)
}

// ListPreviewEnvironmentsByAppPage is ListPreviewEnvironmentsByApp bounded in SQL; a negative limit reads every row.
func (db *DB) ListPreviewEnvironmentsByAppPage(ctx context.Context, appName string, limit, offset int) ([]PreviewEnvironment, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+previewEnvironmentColumns+`
		FROM preview_environments WHERE app_name = ? ORDER BY pr_number DESC, id DESC
		LIMIT ? OFFSET ?
	`, appName, limit, max(offset, 0))
	if err != nil {
		return nil, fmt.Errorf("store: list preview environments for %q: %w", appName, err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []PreviewEnvironment
	for rows.Next() {
		p, err := scanPreviewEnvironment(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan preview environment row: %w", err)
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate preview environment rows: %w", err)
	}
	return out, nil
}

// DeletePreviewEnvironment removes a preview environment row once its
// app/services and domain have actually been torn down; returns
// ErrPreviewEnvironmentNotFound if id doesn't exist. A partially-failed
// teardown instead calls UpdatePreviewEnvironment with a Failed status
// and a StatusReason, keeping the row so the manual teardown action has
// something to retry.
func (db *DB) DeletePreviewEnvironment(ctx context.Context, id string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete preview environment %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	// A reopened pull request reuses the app id, so its old guest links must not come back.
	// One transaction with the delete, so no link is saved in between.
	if _, err := tx.ExecContext(ctx, `UPDATE app_guest_links SET revoked_at = ? WHERE revoked_at = '' AND app IN (SELECT preview_app_id FROM preview_environments WHERE id = ?)`, gateTime(time.Now()), id); err != nil {
		return fmt.Errorf("store: end guest links of preview %q: %w", id, err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM preview_environments WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete preview environment %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete preview environment %q: rows affected: %w", id, err)
	}
	if n == 0 {
		return ErrPreviewEnvironmentNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete preview environment %q: %w", id, err)
	}
	return nil
}

// ListStalePreviewEnvironments returns every preview environment last
// updated before cutoff, oldest first: the TTL sweep's fallback path for
// a pull-request-closed webhook that never arrived (see
// internal/store/webhook_delivery.go's own reasoning for why that
// happens). String comparison against a UTC RFC3339Nano cutoff, the same
// convention ListWebhookDeliveries's own before-cursor already uses.
func (db *DB) ListStalePreviewEnvironments(ctx context.Context, cutoff time.Time) ([]PreviewEnvironment, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+previewEnvironmentColumns+`
		FROM preview_environments WHERE updated_at < ? ORDER BY updated_at ASC
	`, cutoff.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, fmt.Errorf("store: list stale preview environments: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []PreviewEnvironment
	for rows.Next() {
		p, err := scanPreviewEnvironment(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan preview environment row: %w", err)
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate preview environment rows: %w", err)
	}
	return out, nil
}

const previewEnvironmentColumns = "id, app_name, pr_number, preview_app_id, environment_id, branch, head_sha, domain, status, status_reason, created_at, updated_at, comment_id, is_fork, head_repo, extended_until"

func scanPreviewEnvironment(scan func(dest ...any) error) (*PreviewEnvironment, error) {
	var (
		p                     PreviewEnvironment
		environmentID, domain sql.NullString
		statusReason          sql.NullString
		isFork                int
	)
	if err := scan(&p.ID, &p.AppName, &p.PRNumber, &p.PreviewAppID, &environmentID, &p.Branch, &p.HeadSHA, &domain, &p.Status, &statusReason, &p.CreatedAt, &p.UpdatedAt, &p.CommentID, &isFork, &p.HeadRepo, &p.ExtendedUntil); err != nil {
		return nil, err
	}
	p.EnvironmentID = environmentID.String
	p.Domain = domain.String
	p.StatusReason = statusReason.String
	p.IsFork = isFork != 0
	return &p, nil
}

// ListPreviewEnvironments returns every preview environment across all
// apps, oldest created first: the order eviction and the global usage
// view both need.
func (db *DB) ListPreviewEnvironments(ctx context.Context) ([]PreviewEnvironment, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+previewEnvironmentColumns+`
		FROM preview_environments ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list preview environments: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []PreviewEnvironment
	for rows.Next() {
		p, err := scanPreviewEnvironment(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan preview environment row: %w", err)
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate preview environment rows: %w", err)
	}
	return out, nil
}

// SetPreviewEnvironmentCommentID records the provider comment ID of a
// preview's status comment without touching any other column.
func (db *DB) SetPreviewEnvironmentCommentID(ctx context.Context, id string, commentID int64) error {
	res, err := db.ExecContext(ctx, `UPDATE preview_environments SET comment_id = ? WHERE id = ?`, commentID, id)
	if err != nil {
		return fmt.Errorf("store: set preview environment %q comment id: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set preview environment %q comment id: rows affected: %w", id, err)
	}
	if n == 0 {
		return ErrPreviewEnvironmentNotFound
	}
	return nil
}

// SetPreviewEnvironmentExtendedUntil records an operator-granted expiry for a
// preview without touching any other column.
func (db *DB) SetPreviewEnvironmentExtendedUntil(ctx context.Context, id, until string) error {
	res, err := db.ExecContext(ctx, `UPDATE preview_environments SET extended_until = ? WHERE id = ?`, until, id)
	if err != nil {
		return fmt.Errorf("store: set preview environment %q extension: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set preview environment %q extension: rows affected: %w", id, err)
	}
	if n == 0 {
		return ErrPreviewEnvironmentNotFound
	}
	return nil
}
