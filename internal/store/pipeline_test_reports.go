package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// PipelineTestFailure is one failed test case. Text is redacted before it gets here.
type PipelineTestFailure struct {
	Suite   string `json:"suite,omitempty"`
	Class   string `json:"class,omitempty"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Message string `json:"message,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// PipelineTestReport is the parsed test reports of one job.
type PipelineTestReport struct {
	RunID      string                `json:"-"`
	JobKey     string                `json:"-"`
	Files      int                   `json:"files"`
	Total      int                   `json:"total"`
	Failed     int                   `json:"failed"`
	Errored    int                   `json:"errored"`
	Skipped    int                   `json:"skipped"`
	DurationMS int64                 `json:"duration_ms"`
	Truncated  bool                  `json:"truncated,omitempty"`
	Failures   []PipelineTestFailure `json:"failures,omitempty"`
	Warnings   []string              `json:"warnings,omitempty"`
	// Coverage is the summed totals of the job's coverage reports, nil when it declared none.
	Coverage *PipelineCoverage `json:"coverage,omitempty"`
	// Muted names the muted tests whose failures did not fail the job.
	Muted     []string  `json:"muted,omitempty"`
	CreatedAt time.Time `json:"-"`
}

// PipelineCoverage is a coverage summary: counts only, never file names or source.
type PipelineCoverage struct {
	Format          string  `json:"format"`
	LinesCovered    int64   `json:"lines_covered"`
	LinesTotal      int64   `json:"lines_total"`
	BranchesCovered int64   `json:"branches_covered,omitempty"`
	BranchesTotal   int64   `json:"branches_total,omitempty"`
	Percent         float64 `json:"percent"`
}

// SavePipelineTestReport stores or replaces a job's report.
func (db *DB) SavePipelineTestReport(ctx context.Context, r PipelineTestReport) error {
	// ref: 7cf7bd6712b3
	failures, err := json.Marshal(r.Failures)
	if err != nil {
		return fmt.Errorf("store: encode test failures: %w", err)
	}
	warnings, err := json.Marshal(r.Warnings)
	if err != nil {
		return fmt.Errorf("store: encode test warnings: %w", err)
	}
	coverage := ""
	if r.Coverage != nil {
		cb, err := json.Marshal(r.Coverage)
		if err != nil {
			return fmt.Errorf("store: encode test coverage: %w", err)
		}
		coverage = string(cb)
	}
	muted, err := json.Marshal(r.Muted)
	if err != nil {
		return fmt.Errorf("store: encode muted tests: %w", err)
	}
	_, err = db.ExecContext(ctx, `INSERT OR REPLACE INTO pipeline_test_reports
		(run_id, job_key, files, total, failed, errored, skipped, duration_ms, truncated, failures_json, warnings_json, coverage_json, created_at, muted_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.RunID, r.JobKey, r.Files, r.Total, r.Failed, r.Errored, r.Skipped, r.DurationMS, r.Truncated, string(failures), string(warnings), coverage, r.CreatedAt.UTC().Format(time.RFC3339Nano), string(muted))
	if err != nil {
		return fmt.Errorf("store: save test report: %w", err)
	}
	return nil
}

// ListPipelineTestReports returns a run's reports keyed by job key.
func (db *DB) ListPipelineTestReports(ctx context.Context, runID string) (map[string]PipelineTestReport, error) {
	rows, err := db.QueryContext(ctx, `SELECT job_key, files, total, failed, errored, skipped, duration_ms, truncated, failures_json, warnings_json, coverage_json, muted_json
		FROM pipeline_test_reports WHERE run_id = ?`, runID)
	if err != nil {
		return nil, fmt.Errorf("store: list test reports: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]PipelineTestReport{}
	for rows.Next() {
		r := PipelineTestReport{RunID: runID}
		var failures, warnings, coverage, muted string
		if err := rows.Scan(&r.JobKey, &r.Files, &r.Total, &r.Failed, &r.Errored, &r.Skipped, &r.DurationMS, &r.Truncated, &failures, &warnings, &coverage, &muted); err != nil {
			return nil, fmt.Errorf("store: scan test report: %w", err)
		}
		if err := json.Unmarshal([]byte(failures), &r.Failures); err != nil {
			return nil, fmt.Errorf("store: decode test failures: %w", err)
		}
		if err := json.Unmarshal([]byte(warnings), &r.Warnings); err != nil {
			return nil, fmt.Errorf("store: decode test warnings: %w", err)
		}
		if coverage != "" {
			r.Coverage = &PipelineCoverage{}
			if err := json.Unmarshal([]byte(coverage), r.Coverage); err != nil {
				return nil, fmt.Errorf("store: decode test coverage: %w", err)
			}
		}
		if muted != "" {
			if err := json.Unmarshal([]byte(muted), &r.Muted); err != nil {
				return nil, fmt.Errorf("store: decode muted tests: %w", err)
			}
		}
		out[r.JobKey] = r
	}
	return out, rows.Err()
}
