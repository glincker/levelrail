package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// PipelineTestTiming is a test's average duration across trusted runs.
type PipelineTestTiming struct {
	Suite      string
	Class      string
	Name       string
	DurationMS int64
}

// TrustedPipelineTestTimings reads past timings of one job, leaving out run excludeRun
// and every pull request, isolated or held run.
func (db *DB) TrustedPipelineTestTimings(ctx context.Context, pipelineID, jobKey, excludeRun string) ([]PipelineTestTiming, error) {
	// ref: 3d6abf3978e2
	rows, err := db.reader().QueryContext(ctx, `SELECT t.suite, t.class, t.name, CAST(AVG(x.duration_ms) AS INTEGER)
		FROM pipeline_tests t
		JOIN pipeline_test_results x ON x.test_id = t.id
		JOIN pipeline_runs r ON r.id = x.run_id
		WHERE t.pipeline_id = ? AND t.job_key = ? AND r.id <> ? AND x.status <> ?
			AND r.pr_number = 0 AND r.trigger_kind <> 'pull_request' AND r.isolation = '' AND r.hold_state = ''
		GROUP BY t.id`, pipelineID, jobKey, excludeRun, TestSkipped)
	if err != nil {
		return nil, fmt.Errorf("store: test timings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PipelineTestTiming
	for rows.Next() {
		var t PipelineTestTiming
		if err := rows.Scan(&t.Suite, &t.Class, &t.Name, &t.DurationMS); err != nil {
			return nil, fmt.Errorf("store: scan test timing: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: test timings: %w", err)
	}
	return out, nil
}

// PipelineTestSplit is the shard plan the shards of one job share.
type PipelineTestSplit struct {
	// Shards maps a test to its 1 based shard.
	Shards map[string]int `json:"shards"`
	Timed  bool           `json:"timed"`
}

// SharePipelineTestSplit stores plan unless the run already has one for splitKey, and
// returns the stored one, so every shard follows the same plan.
func (db *DB) SharePipelineTestSplit(ctx context.Context, runID, splitKey string, plan PipelineTestSplit, now time.Time) (PipelineTestSplit, error) {
	raw, err := json.Marshal(plan)
	if err != nil {
		return PipelineTestSplit{}, fmt.Errorf("store: encode test split: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO pipeline_test_splits (run_id, split_key, plan_json, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (run_id, split_key) DO NOTHING`, runID, splitKey, string(raw), now.UTC().Format(time.RFC3339Nano)); err != nil {
		return PipelineTestSplit{}, fmt.Errorf("store: save test split: %w", err)
	}
	var got string
	if err := db.QueryRowContext(ctx, `SELECT plan_json FROM pipeline_test_splits WHERE run_id = ? AND split_key = ?`, runID, splitKey).Scan(&got); err != nil {
		return PipelineTestSplit{}, fmt.Errorf("store: load test split: %w", err)
	}
	var out PipelineTestSplit
	if err := json.Unmarshal([]byte(got), &out); err != nil {
		return PipelineTestSplit{}, fmt.Errorf("store: decode test split: %w", err)
	}
	return out, nil
}
