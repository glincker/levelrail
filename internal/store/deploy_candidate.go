package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Deploy candidate statuses. Whether a running one is healthy comes from the reconciler's conditions.
const (
	DeployCandidateBuilding = "building"
	DeployCandidateRunning  = "running"
	DeployCandidateFailed   = "failed"
	DeployCandidateRemoving = "removing"
)

var (
	// ErrDeployCandidateNotFound means the app has no candidate, or a newer one replaced it.
	ErrDeployCandidateNotFound = errors.New("store: deploy candidate not found")
	// ErrDeployCandidateExists means the app already has a candidate.
	ErrDeployCandidateExists = errors.New("store: the app already has a deploy candidate")
)

// DeployCandidate is a version of an app that runs in its own service, behind the sign-in, before it goes live.
type DeployCandidate struct {
	ID          string
	AppName     string
	ServiceName string
	Status      string
	Reason      string
	Image       string
	// ImageID is the local image ID of a built image, so a tag that moved is never promoted.
	ImageID   string
	GitRef    string
	CommitSHA string
	Host      string
	// StaticDir holds the built files of a static site's candidate, which has no service; StaticDigest is their content.
	StaticDir    string
	StaticDigest string
	// BaseImage and ConfigHash are the live app's when the copy started. For a static site BaseImage is
	// the directory it was served from.
	BaseImage  string
	ConfigHash string
	AttemptID  string
	CreatedBy  string
	CreatedAt  time.Time
	ExpiresAt  time.Time
}

const deployCandidateColumns = `id, app_name, service_name, status, reason, image, image_id, git_ref, commit_sha, host, base_image, config_hash, attempt_id, created_by, created_at, expires_at, static_dir, static_digest`

func scanDeployCandidate(scan func(...any) error) (DeployCandidate, error) {
	var c DeployCandidate
	var created, expires string
	if err := scan(&c.ID, &c.AppName, &c.ServiceName, &c.Status, &c.Reason, &c.Image, &c.ImageID, &c.GitRef, &c.CommitSHA,
		&c.Host, &c.BaseImage, &c.ConfigHash, &c.AttemptID, &c.CreatedBy, &created, &expires, &c.StaticDir, &c.StaticDigest); err != nil {
		return DeployCandidate{}, err
	}
	var err error
	if c.CreatedAt, err = time.Parse(time.RFC3339, created); err != nil {
		return DeployCandidate{}, fmt.Errorf("parse created_at: %w", err)
	}
	if c.ExpiresAt, err = time.Parse(time.RFC3339, expires); err != nil {
		return DeployCandidate{}, fmt.Errorf("parse expires_at: %w", err)
	}
	return c, nil
}

// CreateDeployCandidate inserts c; an app holds at most one candidate.
func (db *DB) CreateDeployCandidate(ctx context.Context, c DeployCandidate) error {
	res, err := db.ExecContext(ctx, `INSERT INTO deploy_candidates (`+deployCandidateColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		c.ID, c.AppName, c.ServiceName, c.Status, c.Reason, c.Image, c.ImageID, c.GitRef, c.CommitSHA, c.Host, c.BaseImage,
		c.ConfigHash, c.AttemptID, c.CreatedBy, c.CreatedAt.UTC().Format(time.RFC3339), c.ExpiresAt.UTC().Format(time.RFC3339), c.StaticDir, c.StaticDigest)
	if err != nil {
		return fmt.Errorf("store: create deploy candidate of %q: %w", c.AppName, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("store: create deploy candidate of %q: %w", c.AppName, err)
	} else if n == 0 {
		return ErrDeployCandidateExists
	}
	return nil
}

// UpdateDeployCandidate writes the mutable fields of c. A row on its way out is
// never revived: it reports ErrDeployCandidateNotFound like a missing one.
func (db *DB) UpdateDeployCandidate(ctx context.Context, c DeployCandidate) error {
	res, err := db.ExecContext(ctx, `UPDATE deploy_candidates SET status = ?, reason = ?, image = ?, image_id = ?, commit_sha = ?,
		base_image = ?, config_hash = ?, attempt_id = ?, static_dir = ?, static_digest = ? WHERE id = ? AND status <> ?`,
		c.Status, c.Reason, c.Image, c.ImageID, c.CommitSHA, c.BaseImage, c.ConfigHash, c.AttemptID, c.StaticDir, c.StaticDigest, c.ID, DeployCandidateRemoving)
	if err != nil {
		return fmt.Errorf("store: update deploy candidate of %q: %w", c.AppName, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("store: update deploy candidate of %q: %w", c.AppName, err)
	} else if n == 0 {
		return ErrDeployCandidateNotFound
	}
	return nil
}

// GetDeployCandidate returns appName's candidate.
func (db *DB) GetDeployCandidate(ctx context.Context, appName string) (DeployCandidate, error) {
	c, err := scanDeployCandidate(db.reader().QueryRowContext(ctx, `SELECT `+deployCandidateColumns+` FROM deploy_candidates WHERE app_name = ?`, appName).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return DeployCandidate{}, ErrDeployCandidateNotFound
	}
	if err != nil {
		return DeployCandidate{}, fmt.Errorf("store: get deploy candidate of %q: %w", appName, err)
	}
	return c, nil
}

// ListDeployCandidates returns every candidate, oldest first.
func (db *DB) ListDeployCandidates(ctx context.Context) ([]DeployCandidate, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+deployCandidateColumns+` FROM deploy_candidates ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list deploy candidates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeployCandidate
	for rows.Next() {
		c, err := scanDeployCandidate(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan deploy candidate: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list deploy candidates: %w", err)
	}
	return out, nil
}

// MarkDeployCandidateRemoving records that the candidate must go, so an interrupted removal is finished later.
func (db *DB) MarkDeployCandidateRemoving(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `UPDATE deploy_candidates SET status = ? WHERE id = ?`, DeployCandidateRemoving, id); err != nil {
		return fmt.Errorf("store: mark deploy candidate %q removing: %w", id, err)
	}
	return nil
}

// DeleteDeployCandidate removes the row; a missing row is not an error.
func (db *DB) DeleteDeployCandidate(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM deploy_candidates WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete deploy candidate %q: %w", id, err)
	}
	return nil
}
