package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// PipelineTestMute lets one known failing test stop failing its job until it expires.
type PipelineTestMute struct {
	ID         int64
	PipelineID string
	JobKey     string
	Suite      string
	Class      string
	Name       string
	Reason     string
	CreatedBy  string
	CreatedAt  time.Time
	ExpiresAt  time.Time
}

// ErrPipelineTestMuteNotFound means the pipeline has no such test or mute.
var ErrPipelineTestMuteNotFound = errors.New("store: test mute not found")

// GetPipelineTest returns one test identity of a pipeline.
func (db *DB) GetPipelineTest(ctx context.Context, pipelineID string, id int64) (PipelineTest, error) {
	// ref: e4ec3fde2b3d
	t := PipelineTest{ID: id}
	err := db.reader().QueryRowContext(ctx, `SELECT job_key, suite, class, name FROM pipeline_tests WHERE id = ? AND pipeline_id = ?`, id, pipelineID).
		Scan(&t.JobKey, &t.Suite, &t.Class, &t.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return PipelineTest{}, ErrPipelineTestMuteNotFound
	}
	if err != nil {
		return PipelineTest{}, fmt.Errorf("store: get test: %w", err)
	}
	return t, nil
}

// SavePipelineTestMute creates or replaces the mute of one test and drops the pipeline's expired ones.
func (db *DB) SavePipelineTestMute(ctx context.Context, m PipelineTestMute) (PipelineTestMute, error) {
	if _, err := db.ExecContext(ctx, `DELETE FROM pipeline_test_mutes WHERE pipeline_id = ? AND julianday(expires_at) <= julianday(?)`,
		m.PipelineID, formatTime(m.CreatedAt)); err != nil {
		return PipelineTestMute{}, fmt.Errorf("store: drop expired test mutes: %w", err)
	}
	err := db.QueryRowContext(ctx, `INSERT INTO pipeline_test_mutes (pipeline_id, job_key, suite, class, name, reason, created_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (pipeline_id, job_key, suite, class, name) DO UPDATE SET reason = excluded.reason,
			created_by = excluded.created_by, created_at = excluded.created_at, expires_at = excluded.expires_at
		RETURNING id`,
		m.PipelineID, m.JobKey, m.Suite, m.Class, m.Name, m.Reason, m.CreatedBy, formatTime(m.CreatedAt), formatTime(m.ExpiresAt)).Scan(&m.ID)
	if err != nil {
		return PipelineTestMute{}, fmt.Errorf("store: save test mute: %w", err)
	}
	return m, nil
}

// ListActivePipelineTestMutes returns the pipeline's mutes that have not expired at now.
func (db *DB) ListActivePipelineTestMutes(ctx context.Context, pipelineID string, now time.Time) ([]PipelineTestMute, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT id, job_key, suite, class, name, reason, created_by, created_at, expires_at
		FROM pipeline_test_mutes WHERE pipeline_id = ? ORDER BY id`, pipelineID)
	if err != nil {
		return nil, fmt.Errorf("store: list test mutes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PipelineTestMute
	for rows.Next() {
		m := PipelineTestMute{PipelineID: pipelineID}
		var created, expires string
		if err := rows.Scan(&m.ID, &m.JobKey, &m.Suite, &m.Class, &m.Name, &m.Reason, &m.CreatedBy, &created, &expires); err != nil {
			return nil, fmt.Errorf("store: scan test mute: %w", err)
		}
		if m.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
			return nil, fmt.Errorf("store: parse test mute time: %w", err)
		}
		if m.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires); err != nil {
			return nil, fmt.Errorf("store: parse test mute expiry: %w", err)
		}
		if m.ExpiresAt.After(now) {
			out = append(out, m)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list test mutes: %w", err)
	}
	return out, nil
}

// DeletePipelineTestMute removes one mute of the pipeline and returns what it covered.
func (db *DB) DeletePipelineTestMute(ctx context.Context, pipelineID string, id int64) (PipelineTestMute, error) {
	m := PipelineTestMute{ID: id, PipelineID: pipelineID}
	err := db.QueryRowContext(ctx, `DELETE FROM pipeline_test_mutes WHERE id = ? AND pipeline_id = ? RETURNING job_key, suite, class, name`, id, pipelineID).
		Scan(&m.JobKey, &m.Suite, &m.Class, &m.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return PipelineTestMute{}, ErrPipelineTestMuteNotFound
	}
	if err != nil {
		return PipelineTestMute{}, fmt.Errorf("store: delete test mute: %w", err)
	}
	return m, nil
}
