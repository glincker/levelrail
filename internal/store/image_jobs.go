package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// Image job states. Starting covers the image pull; starting and running are unfinished.
const (
	ImageJobStarting    = "starting"
	ImageJobRunning     = "running"
	ImageJobSucceeded   = "succeeded"
	ImageJobFailed      = "failed"
	ImageJobTimedOut    = "timed_out"
	ImageJobCancelled   = "cancelled"
	ImageJobInterrupted = "interrupted"
)

// ErrImageJobNotFound is returned when the project has no such job, or no unfinished one on an update.
var ErrImageJobNotFound = errors.New("store: image job not found")

// ImageJob is one run of an image in a project, without an app.
type ImageJob struct {
	ID            string
	ProjectID     string
	EnvironmentID string
	// Image is what the caller asked for, ImageRef what ran (pinned to a digest when it is known).
	Image    string
	ImageRef string
	Command  string
	// EnvNames are the variable names the run got. Values are never stored.
	EnvNames       []string
	MemoryLimitMB  int
	CPULimitMillis int
	TimeoutSeconds int
	Status         string
	Reason         string
	ExitCode       *int
	Output         string
	// OutputStart counts the bytes dropped before Output, so a reader can tell what it already showed.
	OutputStart int64
	CreatedBy   string
	CreatedAt   string
	StartedAt   string
	FinishedAt  string
}

const (
	imageJobSummaryColumns = `id, project_id, environment_id, image, image_ref, command, env_names, memory_limit_mb, cpu_limit_millis,
	timeout_seconds, status, reason, exit_code, output_start, created_by, created_at, started_at, finished_at`
	imageJobColumns = imageJobSummaryColumns + `, output`
)

// CreateImageJob stores a new run and drops the oldest finished runs of the project past keep.
func (db *DB) CreateImageJob(ctx context.Context, j ImageJob, keep int) error {
	// ref: afff130e7d0c
	names, err := json.Marshal(append([]string{}, j.EnvNames...))
	if err != nil {
		return fmt.Errorf("store: encode image job variables: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO image_jobs (`+imageJobColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.ProjectID, j.EnvironmentID, j.Image, j.ImageRef, secretmask.Mask(j.Command), string(names), j.MemoryLimitMB, j.CPULimitMillis,
		j.TimeoutSeconds, j.Status, secretmask.Mask(j.Reason), j.ExitCode, j.OutputStart, j.CreatedBy, j.CreatedAt, j.StartedAt, j.FinishedAt,
		secretmask.Mask(j.Output)); err != nil {
		return fmt.Errorf("store: create image job in %q: %w", j.ProjectID, err)
	}
	if keep <= 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM image_jobs WHERE project_id = ? AND finished_at <> '' AND id NOT IN (
		SELECT id FROM image_jobs WHERE project_id = ? ORDER BY created_at DESC, id DESC LIMIT ?)`, j.ProjectID, j.ProjectID, keep); err != nil {
		return fmt.Errorf("store: prune image jobs of %q: %w", j.ProjectID, err)
	}
	return nil
}

// UpdateImageJob writes the progress and result of an unfinished run. ErrImageJobNotFound means it
// already finished or was deleted with its project.
func (db *DB) UpdateImageJob(ctx context.Context, j ImageJob) error {
	res, err := db.ExecContext(ctx, `UPDATE image_jobs
		SET status = ?, reason = ?, exit_code = ?, output = ?, output_start = ?, started_at = ?, finished_at = ?
		WHERE id = ? AND finished_at = ''`,
		j.Status, secretmask.Mask(j.Reason), j.ExitCode, secretmask.Mask(j.Output), j.OutputStart, j.StartedAt, j.FinishedAt, j.ID)
	if err != nil {
		return fmt.Errorf("store: update image job %q: %w", j.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update image job %q: %w", j.ID, err)
	}
	if n == 0 {
		return ErrImageJobNotFound
	}
	return nil
}

// GetImageJob loads one run of one project with its output.
func (db *DB) GetImageJob(ctx context.Context, projectID, id string) (ImageJob, error) {
	rows, err := db.queryImageJobs(ctx, true, `WHERE project_id = ? AND id = ?`, projectID, id)
	if err != nil {
		return ImageJob{}, err
	}
	if len(rows) == 0 {
		return ImageJob{}, ErrImageJobNotFound
	}
	return rows[0], nil
}

// ListImageJobs returns the runs of one project without output, newest first.
func (db *DB) ListImageJobs(ctx context.Context, projectID string) ([]ImageJob, error) {
	return db.queryImageJobs(ctx, false, `WHERE project_id = ? ORDER BY created_at DESC, id DESC`, projectID)
}

// ListUnfinishedImageJobs returns the runs of every project that have no result yet, with output.
func (db *DB) ListUnfinishedImageJobs(ctx context.Context) ([]ImageJob, error) {
	return db.queryImageJobs(ctx, true, `WHERE finished_at = '' ORDER BY created_at`)
}

func (db *DB) queryImageJobs(ctx context.Context, withOutput bool, where string, args ...any) ([]ImageJob, error) {
	cols := imageJobSummaryColumns
	if withOutput {
		cols = imageJobColumns
	}
	rows, err := db.QueryContext(ctx, `SELECT `+cols+` FROM image_jobs `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list image jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ImageJob
	for rows.Next() {
		var (
			j     ImageJob
			names string
			exit  sql.NullInt64
		)
		dest := []any{&j.ID, &j.ProjectID, &j.EnvironmentID, &j.Image, &j.ImageRef, &j.Command, &names, &j.MemoryLimitMB, &j.CPULimitMillis,
			&j.TimeoutSeconds, &j.Status, &j.Reason, &exit, &j.OutputStart, &j.CreatedBy, &j.CreatedAt, &j.StartedAt, &j.FinishedAt}
		if withOutput {
			dest = append(dest, &j.Output)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("store: scan image job: %w", err)
		}
		if err := json.Unmarshal([]byte(names), &j.EnvNames); err != nil {
			return nil, fmt.Errorf("store: decode image job variables of %q: %w", j.ID, err)
		}
		if exit.Valid {
			code := int(exit.Int64)
			j.ExitCode = &code
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list image jobs: %w", err)
	}
	return out, nil
}

// ImageJobTime formats a timestamp so that text order is time order.
func ImageJobTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}
