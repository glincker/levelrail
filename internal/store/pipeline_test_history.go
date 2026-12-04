package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Outcomes of one test in one run.
const (
	TestPassed  = "passed"
	TestFailed  = "failed"
	TestErrored = "errored"
	TestSkipped = "skipped"
)

// PipelineTestCase is one test case of a job's reports. Text is redacted before it gets here.
type PipelineTestCase struct {
	Suite  string
	Class  string
	Name   string
	Status string
	// Mixed means the test both passed and failed within this run.
	Mixed      bool
	DurationMS int64
}

// PipelineTestHistoryLimits bound the history. MaxCases 0 turns recording off.
type PipelineTestHistoryLimits struct {
	MaxCases     int
	KeepRuns     int
	MaxRows      int
	MaxTotalRows int
}

// PipelineTest identifies one test of a pipeline job.
type PipelineTest struct {
	ID     int64
	JobKey string
	Suite  string
	Class  string
	Name   string
}

// PipelineTestObservation is a test's result in one run.
type PipelineTestObservation struct {
	RunID      string
	RunNumber  int
	Ref        string
	CommitSHA  string
	Status     string
	Mixed      bool
	DurationMS int64
	At         time.Time
}

// PipelineTestFilter narrows a history scan; zero fields match everything.
type PipelineTestFilter struct {
	Ref    string
	JobKey string
	// Query matches part of the suite, class or name.
	Query  string
	TestID int64
}

// PipelineTestRun is a run that has recorded test results.
type PipelineTestRun struct {
	ID        string
	Number    int
	Ref       string
	CommitSHA string
}

// ErrNoPipelineTestResults means no run matched.
var ErrNoPipelineTestResults = errors.New("store: no test results")

func testFailing(status string) bool { return status == TestFailed || status == TestErrored }

func statusRank(s string) int {
	switch s {
	case TestFailed, TestErrored:
		return 2
	case TestPassed:
		return 1
	}
	return 0
}

// boundTestCases merges repeated identities and keeps at most limit, failures first.
func boundTestCases(cases []PipelineTestCase, limit int) []PipelineTestCase {
	type key struct{ suite, class, name string }
	at := make(map[key]int, len(cases))
	out := make([]PipelineTestCase, 0, len(cases))
	for _, c := range cases {
		k := key{c.Suite, c.Class, c.Name}
		i, seen := at[k]
		if !seen {
			at[k] = len(out)
			out = append(out, c)
			continue
		}
		prev := out[i]
		mixed := prev.Mixed || c.Mixed ||
			(prev.Status == TestPassed && testFailing(c.Status)) || (testFailing(prev.Status) && c.Status == TestPassed)
		if statusRank(c.Status) > statusRank(prev.Status) {
			prev = c
		}
		prev.Mixed = mixed
		out[i] = prev
	}
	if len(out) <= limit {
		return out
	}
	notable := func(c PipelineTestCase) int {
		if c.Mixed || testFailing(c.Status) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b PipelineTestCase) int { return notable(a) - notable(b) })
	return out[:limit]
}

// RecordPipelineTestResults stores one job's cases for a run and applies the retention limits.
// Recording a run's job again keeps one row per test and marks a pass and fail pair as mixed.
func (db *DB) RecordPipelineTestResults(ctx context.Context, pipelineID, runID, jobKey string, cases []PipelineTestCase, lim PipelineTestHistoryLimits, now time.Time) error {
	if lim.MaxCases <= 0 || len(cases) == 0 {
		return nil
	}
	cases = boundTestCases(cases, lim.MaxCases)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: record test results: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertTestResults(ctx, tx, pipelineID, runID, jobKey, cases, formatTime(now)); err != nil {
		return err
	}
	if err := pruneTestResults(ctx, tx, pipelineID, lim); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit test results: %w", err)
	}
	return nil
}

func insertTestResults(ctx context.Context, tx *sql.Tx, pipelineID, runID, jobKey string, cases []PipelineTestCase, at string) error {
	ident, err := tx.PrepareContext(ctx, `INSERT INTO pipeline_tests (pipeline_id, job_key, suite, class, name) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (pipeline_id, job_key, suite, class, name) DO UPDATE SET name = excluded.name RETURNING id`)
	if err != nil {
		return fmt.Errorf("store: prepare test identity: %w", err)
	}
	defer func() { _ = ident.Close() }()
	result, err := tx.PrepareContext(ctx, `INSERT INTO pipeline_test_results (test_id, pipeline_id, run_id, status, mixed, duration_ms, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (test_id, run_id) DO UPDATE SET
			mixed = pipeline_test_results.mixed OR excluded.mixed
				OR (pipeline_test_results.status = 'passed' AND excluded.status IN ('failed', 'errored'))
				OR (pipeline_test_results.status IN ('failed', 'errored') AND excluded.status = 'passed'),
			status = excluded.status, duration_ms = excluded.duration_ms`)
	if err != nil {
		return fmt.Errorf("store: prepare test result: %w", err)
	}
	defer func() { _ = result.Close() }()
	for _, c := range cases {
		var id int64
		if err := ident.QueryRowContext(ctx, pipelineID, jobKey, c.Suite, c.Class, c.Name).Scan(&id); err != nil {
			return fmt.Errorf("store: save test identity: %w", err)
		}
		if _, err := result.ExecContext(ctx, id, pipelineID, runID, c.Status, c.Mixed, c.DurationMS, at); err != nil {
			return fmt.Errorf("store: save test result: %w", err)
		}
	}
	return nil
}

// pruneTestResults applies run, per pipeline and instance wide caps, oldest first.
func pruneTestResults(ctx context.Context, tx *sql.Tx, pipelineID string, lim PipelineTestHistoryLimits) error {
	if lim.KeepRuns > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM pipeline_test_results WHERE run_id IN (
				SELECT r.id FROM pipeline_runs r WHERE r.pipeline_id = ?
					AND EXISTS (SELECT 1 FROM pipeline_test_results x WHERE x.run_id = r.id)
				ORDER BY r.number DESC LIMIT -1 OFFSET ?)`, pipelineID, lim.KeepRuns); err != nil {
			return fmt.Errorf("store: prune test runs: %w", err)
		}
	}
	if lim.MaxRows > 0 {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pipeline_test_results WHERE pipeline_id = ?`, pipelineID).Scan(&n); err != nil {
			return fmt.Errorf("store: count test results: %w", err)
		}
		if n > lim.MaxRows {
			if _, err := tx.ExecContext(ctx, `DELETE FROM pipeline_test_results WHERE id IN (
					SELECT x.id FROM pipeline_test_results x JOIN pipeline_runs r ON r.id = x.run_id WHERE x.pipeline_id = ?
					ORDER BY r.number, (x.status = 'passed' AND x.mixed = 0) DESC, x.id LIMIT ?)`, pipelineID, n-lim.MaxRows); err != nil {
				return fmt.Errorf("store: prune test results: %w", err)
			}
		}
	}
	if lim.MaxTotalRows > 0 {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pipeline_test_results`).Scan(&n); err != nil {
			return fmt.Errorf("store: count all test results: %w", err)
		}
		if n > lim.MaxTotalRows {
			if _, err := tx.ExecContext(ctx, `DELETE FROM pipeline_test_results WHERE id IN (
					SELECT id FROM pipeline_test_results ORDER BY id LIMIT ?)`, n-lim.MaxTotalRows); err != nil {
				return fmt.Errorf("store: prune all test results: %w", err)
			}
			pipelineID = ""
		}
	}
	// Identities without results are dropped, so they stay bounded by the rows above.
	q, args := `DELETE FROM pipeline_tests WHERE NOT EXISTS (SELECT 1 FROM pipeline_test_results x WHERE x.test_id = pipeline_tests.id)`, []any{}
	if pipelineID != "" {
		q, args = q+` AND pipeline_id = ?`, append(args, pipelineID)
	}
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("store: prune test identities: %w", err)
	}
	return nil
}

// LatestPipelineTestRun returns the highest numbered run with results, optionally on one ref.
func (db *DB) LatestPipelineTestRun(ctx context.Context, pipelineID, ref string) (PipelineTestRun, error) {
	q := `SELECT r.id, r.number, r.ref, r.commit_sha FROM pipeline_runs r
		WHERE r.pipeline_id = ? AND EXISTS (SELECT 1 FROM pipeline_test_results x WHERE x.run_id = r.id)`
	args := []any{pipelineID}
	if ref != "" {
		q, args = q+` AND r.ref = ?`, append(args, ref)
	}
	var r PipelineTestRun
	err := db.QueryRowContext(ctx, q+` ORDER BY r.number DESC LIMIT 1`, args...).Scan(&r.ID, &r.Number, &r.Ref, &r.CommitSHA)
	if errors.Is(err, sql.ErrNoRows) {
		return PipelineTestRun{}, ErrNoPipelineTestResults
	}
	if err != nil {
		return PipelineTestRun{}, fmt.Errorf("store: latest test run: %w", err)
	}
	return r, nil
}

// ScanPipelineTestHistory calls fn once per matching test with its results, oldest run first.
// fn must not query the database.
func (db *DB) ScanPipelineTestHistory(ctx context.Context, pipelineID string, f PipelineTestFilter, fn func(PipelineTest, []PipelineTestObservation)) error {
	q := `SELECT t.id, t.job_key, t.suite, t.class, t.name, r.id, r.number, r.ref, r.commit_sha, x.status, x.mixed, x.duration_ms, x.created_at
		FROM pipeline_test_results x
		JOIN pipeline_tests t ON t.id = x.test_id
		JOIN pipeline_runs r ON r.id = x.run_id
		WHERE x.pipeline_id = ?`
	args := []any{pipelineID}
	if f.TestID != 0 {
		q, args = q+` AND x.test_id = ?`, append(args, f.TestID)
	}
	if f.Ref != "" {
		q, args = q+` AND r.ref = ?`, append(args, f.Ref)
	}
	if f.JobKey != "" {
		q, args = q+` AND t.job_key = ?`, append(args, f.JobKey)
	}
	if f.Query != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Query) + "%"
		q += ` AND (t.name LIKE ? ESCAPE '\' OR t.class LIKE ? ESCAPE '\' OR t.suite LIKE ? ESCAPE '\')`
		args = append(args, like, like, like)
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY x.test_id, r.number`, args...)
	if err != nil {
		return fmt.Errorf("store: scan test history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var cur PipelineTest
	var obs []PipelineTestObservation
	for rows.Next() {
		var t PipelineTest
		var o PipelineTestObservation
		var at string
		if err := rows.Scan(&t.ID, &t.JobKey, &t.Suite, &t.Class, &t.Name, &o.RunID, &o.RunNumber, &o.Ref, &o.CommitSHA, &o.Status, &o.Mixed, &o.DurationMS, &at); err != nil {
			return fmt.Errorf("store: scan test result: %w", err)
		}
		if o.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return fmt.Errorf("store: parse test result time: %w", err)
		}
		if t.ID != cur.ID {
			if len(obs) > 0 {
				fn(cur, obs)
			}
			cur, obs = t, nil
		}
		obs = append(obs, o)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: scan test history: %w", err)
	}
	if len(obs) > 0 {
		fn(cur, obs)
	}
	return nil
}
