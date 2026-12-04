package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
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
	// MaxRows bounds the results read, newest runs first; 0 reads them all.
	MaxRows int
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
	// ref: 907682af546f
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

const (
	// testPruneBatch bounds one delete statement so pruning releases the writer between batches.
	testPruneBatch = 1000
	// testTotalCheckDivisor: the instance wide count runs once per 1/N of the cap inserted.
	testTotalCheckDivisor = 100
)

// testPruneState serializes pruning and paces the instance wide count.
type testPruneState struct {
	mu      sync.Mutex
	pending int
	checked bool
}

// caseCap keeps one job's insert within every row cap, so pruning never has to delete it.
func caseCap(lim PipelineTestHistoryLimits) int {
	n := lim.MaxCases
	for _, c := range []int{lim.MaxRows, lim.MaxTotalRows} {
		if c > 0 {
			n = min(n, c)
		}
	}
	return n
}

// RecordPipelineTestResults stores one job's cases for a run and applies the retention limits.
// Recording a run's job again keeps one row per test and marks a pass and fail pair as mixed.
func (db *DB) RecordPipelineTestResults(ctx context.Context, pipelineID, runID, jobKey string, cases []PipelineTestCase, lim PipelineTestHistoryLimits, now time.Time) error {
	if lim.MaxCases <= 0 || len(cases) == 0 {
		return nil
	}
	cases = boundTestCases(cases, caseCap(lim))
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: record test results: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertTestResults(ctx, tx, pipelineID, runID, jobKey, cases, formatTime(now)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit test results: %w", err)
	}
	return db.pruneTestResults(ctx, pipelineID, runID, len(cases), lim)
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

// pruneTestResults applies the per ref, per pipeline and instance wide caps after the insert committed.
func (db *DB) pruneTestResults(ctx context.Context, pipelineID, runID string, added int, lim PipelineTestHistoryLimits) error {
	db.testPrune.mu.Lock()
	defer db.testPrune.mu.Unlock()
	if lim.KeepRuns > 0 {
		if err := db.pruneTestRuns(ctx, pipelineID, runID, lim.KeepRuns); err != nil {
			return err
		}
	}
	if lim.MaxRows > 0 {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pipeline_test_results WHERE pipeline_id = ?`, pipelineID).Scan(&n); err != nil {
			return fmt.Errorf("store: count test results: %w", err)
		}
		if _, err := db.evictTestRows(ctx, pipelineID, runID, true, n-lim.MaxRows); err != nil {
			return err
		}
	}
	if err := db.dropOrphanTests(ctx, pipelineID); err != nil {
		return err
	}
	if lim.MaxTotalRows <= 0 {
		return nil
	}
	db.testPrune.pending += added
	if db.testPrune.checked && db.testPrune.pending < lim.MaxTotalRows/testTotalCheckDivisor {
		return nil
	}
	short, err := db.pruneTotalTestRows(ctx, runID, lim.MaxTotalRows)
	if err != nil {
		return err
	}
	// Rows held back for the current run are looked at again on the next record.
	db.testPrune.pending, db.testPrune.checked = 0, !short
	return nil
}

// pruneTestRuns keeps the newest keep runs of each ref, so busy refs never push out a quiet one.
func (db *DB) pruneTestRuns(ctx context.Context, pipelineID, runID string, keep int) error {
	for {
		n, err := db.execCount(ctx, `DELETE FROM pipeline_test_results WHERE id IN (
				SELECT x.id FROM (
					SELECT r.id AS run_id, ROW_NUMBER() OVER (PARTITION BY r.ref ORDER BY r.number DESC) AS depth
					FROM pipeline_runs r WHERE r.pipeline_id = ?
						AND EXISTS (SELECT 1 FROM pipeline_test_results y WHERE y.run_id = r.id)
				) d JOIN pipeline_test_results x ON x.run_id = d.run_id
				WHERE d.depth > ? AND d.run_id <> ? LIMIT ?)`, pipelineID, keep, runID, testPruneBatch)
		if err != nil {
			return fmt.Errorf("store: prune test runs: %w", err)
		}
		if n < testPruneBatch {
			return nil
		}
	}
}

// evictTestRows deletes up to n rows of a pipeline: pull request runs first, then other refs, the
// app's default branch last, oldest first in each. The current run goes last, or never if !takeCurrent.
func (db *DB) evictTestRows(ctx context.Context, pipelineID, runID string, takeCurrent bool, n int) (int, error) {
	done := 0
	for done < n {
		got, err := db.execCount(ctx, `DELETE FROM pipeline_test_results WHERE id IN (
				SELECT x.id FROM pipeline_test_results x
				JOIN pipeline_runs r ON r.id = x.run_id
				LEFT JOIN service_git_sources g ON g.service_name = r.app_name
				WHERE x.pipeline_id = ? AND (? OR x.run_id <> ?)
				ORDER BY x.run_id = ?,
					CASE WHEN r.pr_number > 0 OR r.trigger_kind = 'pull_request' THEN 0
						WHEN r.ref = g.branch OR r.ref = 'refs/heads/' || g.branch THEN 2
						ELSE 1 END,
					r.number, (x.status = 'passed' AND x.mixed = 0) DESC, x.id
				LIMIT ?)`, pipelineID, takeCurrent, runID, runID, min(n-done, testPruneBatch))
		if err != nil {
			return done, fmt.Errorf("store: prune test results: %w", err)
		}
		if got == 0 {
			break
		}
		done += got
	}
	return done, nil
}

type testRowCount struct {
	pipelineID string
	rows       int
}

// fairEvictions takes over rows from the largest pipelines only, leveling them down together.
// counts must be sorted largest first; a pipeline under the resulting level loses nothing.
func fairEvictions(counts []testRowCount, over int) []testRowCount {
	if over <= 0 || len(counts) == 0 {
		return nil
	}
	level, left, n := counts[0].rows, over, 0
	for n < len(counts) && left > 0 {
		n++
		next := 0
		if n < len(counts) {
			next = counts[n].rows
		}
		if cost := (level - next) * n; cost < left {
			level, left = next, left-cost
			continue
		}
		level -= left / n
		left %= n
		break
	}
	out := make([]testRowCount, 0, n)
	for i, c := range counts[:n] {
		take := c.rows - level
		if i < left {
			take++
		}
		if take > 0 {
			out = append(out, testRowCount{c.pipelineID, take})
		}
	}
	return out
}

// pruneTotalTestRows applies the instance wide cap. short means the current run kept it from being met.
func (db *DB) pruneTotalTestRows(ctx context.Context, runID string, maxRows int) (short bool, err error) {
	counts, total, err := db.testRowCounts(ctx)
	if err != nil {
		return false, err
	}
	for _, e := range fairEvictions(counts, total-maxRows) {
		done, err := db.evictTestRows(ctx, e.pipelineID, runID, false, e.rows)
		if err != nil {
			return false, err
		}
		short = short || done < e.rows
		if err := db.dropOrphanTests(ctx, e.pipelineID); err != nil {
			return false, err
		}
	}
	return short, nil
}

func (db *DB) testRowCounts(ctx context.Context) ([]testRowCount, int, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT pipeline_id, COUNT(*) AS n FROM pipeline_test_results GROUP BY pipeline_id ORDER BY n DESC, pipeline_id`)
	if err != nil {
		return nil, 0, fmt.Errorf("store: count all test results: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []testRowCount
	total := 0
	for rows.Next() {
		var c testRowCount
		if err := rows.Scan(&c.pipelineID, &c.rows); err != nil {
			return nil, 0, fmt.Errorf("store: count all test results: %w", err)
		}
		out, total = append(out, c), total+c.rows
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("store: count all test results: %w", err)
	}
	return out, total, nil
}

// dropOrphanTests removes identities without results, so they stay bounded by the result rows.
func (db *DB) dropOrphanTests(ctx context.Context, pipelineID string) error {
	for {
		n, err := db.execCount(ctx, `DELETE FROM pipeline_tests WHERE id IN (
				SELECT t.id FROM pipeline_tests t WHERE t.pipeline_id = ?
					AND NOT EXISTS (SELECT 1 FROM pipeline_test_results x WHERE x.test_id = t.id) LIMIT ?)`, pipelineID, testPruneBatch)
		if err != nil {
			return fmt.Errorf("store: prune test identities: %w", err)
		}
		if n < testPruneBatch {
			return nil
		}
	}
}

func (db *DB) execCount(ctx context.Context, q string, args ...any) (int, error) {
	res, err := db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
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
	err := db.reader().QueryRowContext(ctx, q+` ORDER BY r.number DESC LIMIT 1`, args...).Scan(&r.ID, &r.Number, &r.Ref, &r.CommitSHA)
	if errors.Is(err, sql.ErrNoRows) {
		return PipelineTestRun{}, ErrNoPipelineTestResults
	}
	if err != nil {
		return PipelineTestRun{}, fmt.Errorf("store: latest test run: %w", err)
	}
	return r, nil
}

// ScanPipelineTestHistory calls fn once per matching test, results oldest run first. At most
// f.MaxRows results are read, newest runs first; truncated reports that older ones were left out.
func (db *DB) ScanPipelineTestHistory(ctx context.Context, pipelineID string, f PipelineTestFilter, fn func(PipelineTest, []PipelineTestObservation)) (truncated bool, err error) {
	// CROSS JOIN pins runs as the outer loop, so the run number index yields newest first without a sort.
	q := `SELECT t.id, t.job_key, t.suite, t.class, t.name, r.id, r.number, r.ref, r.commit_sha, x.status, x.mixed, x.duration_ms, x.created_at
		FROM pipeline_runs r
		CROSS JOIN pipeline_test_results x ON x.run_id = r.id
		CROSS JOIN pipeline_tests t ON t.id = x.test_id
		WHERE r.pipeline_id = ?`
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
	q += ` ORDER BY r.number DESC`
	if f.MaxRows > 0 {
		q, args = q+` LIMIT ?`, append(args, f.MaxRows+1)
	}
	rows, err := db.reader().QueryContext(ctx, q, args...)
	if err != nil {
		return false, fmt.Errorf("store: scan test history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	tests := map[int64]PipelineTest{}
	results := map[int64][]PipelineTestObservation{}
	read := 0
	for rows.Next() {
		if f.MaxRows > 0 && read == f.MaxRows {
			truncated = true
			break
		}
		var t PipelineTest
		var o PipelineTestObservation
		var at string
		if err := rows.Scan(&t.ID, &t.JobKey, &t.Suite, &t.Class, &t.Name, &o.RunID, &o.RunNumber, &o.Ref, &o.CommitSHA, &o.Status, &o.Mixed, &o.DurationMS, &at); err != nil {
			return false, fmt.Errorf("store: scan test result: %w", err)
		}
		if o.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return false, fmt.Errorf("store: parse test result time: %w", err)
		}
		tests[t.ID] = t
		results[t.ID] = append(results[t.ID], o)
		read++
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("store: scan test history: %w", err)
	}
	for _, id := range slices.Sorted(maps.Keys(tests)) {
		slices.Reverse(results[id])
		fn(tests[id], results[id])
	}
	return truncated, nil
}
