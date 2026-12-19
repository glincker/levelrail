package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PipelineRun is one execution of a pipeline. Definition is the YAML
// snapshot the run started with.
type PipelineRun struct {
	ID               string
	PipelineID       string
	AppName          string
	Number           int
	TriggerKind      string
	TriggerActor     string
	Ref              string
	CommitSHA        string
	InputsJSON       string
	Definition       string
	ConcurrencyGroup string
	CancelInProgress bool
	Status           string
	Reason           string
	CancelRequested  bool
	CreatedAt        time.Time
	StartedAt        *time.Time
	FinishedAt       *time.Time
	// HoldState is "" for a normal run, or pending/approved/rejected for a
	// run created held for approval. A pending run starts no job.
	HoldState  string
	HoldReason string
	HoldBy     string
	HoldAt     *time.Time
	// ReportProvider, ReportState and ReportURL record the last commit
	// status posted to the git forge (empty when none was). ReportWarning
	// holds why posting failed; a failure never fails the run.
	ReportProvider string
	ReportState    string
	ReportURL      string
	ReportWarning  string
	// TriggerPayload and TriggerContentType hold the body of the inbound
	// webhook that started the run. They are data for jobs to read, never
	// executed.
	TriggerPayload     string
	TriggerContentType string
	// Isolation is "" for a run with the pipeline's credentials, else one of
	// the PipelineIsolation values. Reruns inherit it.
	Isolation string
	// PRNumber is the pull request that started the run, 0 otherwise.
	PRNumber int
	// RerunNote says why this run repeats an earlier one, "" otherwise.
	RerunNote string
}

// Run isolation levels: both get no secrets, tokens or control steps; a fork
// run also gets no job cache and stays off the control plane by default.
const (
	PipelineIsolationRestricted = "restricted"
	PipelineIsolationFork       = "fork"
)

// Run hold states.
const (
	HoldPending  = "pending"
	HoldApproved = "approved"
	HoldRejected = "rejected"
)

const pipelineRunCols = `id, pipeline_id, app_name, number, trigger_kind, trigger_actor, ref, commit_sha, inputs, definition,
	concurrency_group, cancel_in_progress, status, reason, cancel_requested, created_at, started_at, finished_at,
	hold_state, hold_reason, hold_by, hold_at, report_provider, report_state, report_url, report_warning,
	trigger_payload, trigger_content_type, isolation, pr_number, rerun_note`

func scanPipelineRun(scan func(...any) error) (PipelineRun, error) {
	var r PipelineRun
	var created string
	var started, finished, holdAt sql.NullString
	if err := scan(&r.ID, &r.PipelineID, &r.AppName, &r.Number, &r.TriggerKind, &r.TriggerActor, &r.Ref, &r.CommitSHA,
		&r.InputsJSON, &r.Definition, &r.ConcurrencyGroup, &r.CancelInProgress, &r.Status, &r.Reason, &r.CancelRequested,
		&created, &started, &finished, &r.HoldState, &r.HoldReason, &r.HoldBy, &holdAt,
		&r.ReportProvider, &r.ReportState, &r.ReportURL, &r.ReportWarning, &r.TriggerPayload, &r.TriggerContentType, &r.Isolation, &r.PRNumber, &r.RerunNote); err != nil {
		return PipelineRun{}, err
	}
	var err error
	if r.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return PipelineRun{}, fmt.Errorf("parse created_at: %w", err)
	}
	if r.StartedAt, err = parseTimePtr(started); err != nil {
		return PipelineRun{}, fmt.Errorf("parse started_at: %w", err)
	}
	if r.FinishedAt, err = parseTimePtr(finished); err != nil {
		return PipelineRun{}, fmt.Errorf("parse finished_at: %w", err)
	}
	if r.HoldAt, err = parseTimePtr(holdAt); err != nil {
		return PipelineRun{}, fmt.Errorf("parse hold_at: %w", err)
	}
	return r, nil
}

// CreatePipelineRun inserts r as queued and assigns its per-pipeline number.
func (db *DB) CreatePipelineRun(ctx context.Context, r PipelineRun) (PipelineRun, error) {
	defer db.noteChange(ChangePipelines)
	if r.InputsJSON == "" {
		r.InputsJSON = "{}"
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PipelineRun{}, fmt.Errorf("store: create pipeline run: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(number), 0) + 1 FROM pipeline_runs WHERE pipeline_id = ?`, r.PipelineID).Scan(&r.Number); err != nil {
		return PipelineRun{}, fmt.Errorf("store: next pipeline run number: %w", err)
	}
	r.Status = PipelineStatusQueued
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO pipeline_runs (id, pipeline_id, app_name, number, trigger_kind, trigger_actor, ref, commit_sha, inputs, definition,
			concurrency_group, cancel_in_progress, status, reason, cancel_requested, created_at, hold_state, hold_reason,
			trigger_payload, trigger_content_type, isolation, pr_number, rerun_note)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?)
	`, r.ID, r.PipelineID, r.AppName, r.Number, r.TriggerKind, r.TriggerActor, r.Ref, r.CommitSHA, r.InputsJSON, r.Definition,
		r.ConcurrencyGroup, r.CancelInProgress, r.Status, r.Reason, formatTime(r.CreatedAt), r.HoldState, r.HoldReason, r.TriggerPayload, r.TriggerContentType, r.Isolation, r.PRNumber, r.RerunNote); err != nil {
		return PipelineRun{}, fmt.Errorf("store: insert pipeline run: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return PipelineRun{}, fmt.Errorf("store: commit pipeline run: %w", err)
	}
	return r, nil
}

// GetPipelineRun returns a run by ID, or ErrPipelineRunNotFound.
func (db *DB) GetPipelineRun(ctx context.Context, id string) (PipelineRun, error) {
	r, err := scanPipelineRun(db.QueryRowContext(ctx, `SELECT `+pipelineRunCols+` FROM pipeline_runs WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return PipelineRun{}, ErrPipelineRunNotFound
	}
	if err != nil {
		return PipelineRun{}, fmt.Errorf("store: get pipeline run %q: %w", id, err)
	}
	return r, nil
}

// ErrPipelineRunPrefixAmbiguous means a short run id matched several runs.
var ErrPipelineRunPrefixAmbiguous = errors.New("store: pipeline run prefix matches more than one run")

// GetPipelineRunIDByPrefix resolves the short run id used in container and volume names.
// Callers that clean up by prefix must keep the resource when it is ambiguous.
func (db *DB) GetPipelineRunIDByPrefix(ctx context.Context, prefix string) (string, error) {
	rows, err := db.QueryContext(ctx, `SELECT id FROM pipeline_runs WHERE substr(id, 1, ?) = ? LIMIT 2`, len(prefix), prefix)
	if err != nil {
		return "", fmt.Errorf("store: find pipeline run by prefix %q: %w", prefix, err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", fmt.Errorf("store: find pipeline run by prefix %q: %w", prefix, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("store: find pipeline run by prefix %q: %w", prefix, err)
	}
	switch len(ids) {
	case 0:
		return "", ErrPipelineRunNotFound
	case 1:
		return ids[0], nil
	}
	return "", ErrPipelineRunPrefixAmbiguous
}

func (db *DB) queryPipelineRuns(ctx context.Context, where string, args ...any) ([]PipelineRun, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+pipelineRunCols+` FROM pipeline_runs `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query pipeline runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PipelineRun
	for rows.Next() {
		r, err := scanPipelineRun(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan pipeline run: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListPipelineRuns returns an app's runs newest first, optionally limited
// to one pipeline. limit <= 0 defaults to 50.
func (db *DB) ListPipelineRuns(ctx context.Context, app, pipelineID string, limit int) ([]PipelineRun, error) {
	if limit <= 0 {
		limit = 50
	}
	where := `WHERE app_name = ?`
	args := []any{app}
	if pipelineID != "" {
		where += ` AND pipeline_id = ?`
		args = append(args, pipelineID)
	}
	return db.queryPipelineRuns(ctx, where+` ORDER BY created_at DESC, number DESC LIMIT ?`, append(args, limit)...)
}

// LatestPipelineRuns returns the newest run of each given pipeline in one
// query (number is monotonic per pipeline and indexed), with only the columns a status view needs (no definition or logs).
func (db *DB) LatestPipelineRuns(ctx context.Context, ids []string) (map[string]PipelineRun, error) {
	out := make(map[string]PipelineRun, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	marks := make([]string, len(ids))
	for i, id := range ids {
		args[i], marks[i] = id, "?"
	}
	rows, err := db.QueryContext(ctx, `SELECT pipeline_id, status, ref, finished_at FROM (
		SELECT pipeline_id, status, ref, finished_at, ROW_NUMBER() OVER (PARTITION BY pipeline_id ORDER BY number DESC) AS rn
		FROM pipeline_runs WHERE pipeline_id IN (`+strings.Join(marks, ",")+`)) WHERE rn = 1`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: latest pipeline runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var r PipelineRun
		var fin sql.NullString
		if err := rows.Scan(&r.PipelineID, &r.Status, &r.Ref, &fin); err != nil {
			return nil, fmt.Errorf("store: latest pipeline runs: %w", err)
		}
		if r.FinishedAt, err = parseTimePtr(fin); err != nil {
			return nil, fmt.Errorf("store: latest pipeline runs: %w", err)
		}
		out[r.PipelineID] = r
	}
	return out, rows.Err()
}

// LastAlertPipelineRunAt returns when an alert rule last started a run of the pipeline.
// Ordered by insertion: RFC3339Nano text trims zeros and misorders within a second.
func (db *DB) LastAlertPipelineRunAt(ctx context.Context, pipelineID, ruleID string) (time.Time, bool, error) {
	var created string
	err := db.QueryRowContext(ctx, `SELECT created_at FROM pipeline_runs WHERE pipeline_id = ? AND trigger_kind = 'alert'
		AND CASE WHEN json_valid(trigger_payload) THEN json_extract(trigger_payload, '$.rule_id') END = ?
		ORDER BY rowid DESC LIMIT 1`, pipelineID, ruleID).Scan(&created)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("store: last alert run of pipeline %q: %w", pipelineID, err)
	}
	at, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("store: last alert run of pipeline %q: %w", pipelineID, err)
	}
	return at, true, nil
}

// ListActivePipelineRuns returns every queued or running run, oldest first.
func (db *DB) ListActivePipelineRuns(ctx context.Context) ([]PipelineRun, error) {
	return db.queryPipelineRuns(ctx, `WHERE status IN ('queued', 'running') ORDER BY created_at, number`)
}

// ListPipelineRunsInGroup returns active runs sharing a concurrency group.
// Runs held for approval are left out so an unapproved fork pull request
// can never keep a trusted run waiting.
func (db *DB) ListPipelineRunsInGroup(ctx context.Context, group string) ([]PipelineRun, error) {
	return db.queryPipelineRuns(ctx, `WHERE concurrency_group = ? AND status IN ('queued', 'running') AND hold_state != 'pending' ORDER BY created_at, number`, group)
}

// DecidePipelineRunHold records an approver's decision on a held run. It
// reports false when the run is not pending a decision.
func (db *DB) DecidePipelineRunHold(ctx context.Context, id string, approved bool, by string, now time.Time) (bool, error) {
	defer db.noteChange(ChangePipelines)
	state := HoldRejected
	if approved {
		state = HoldApproved
	}
	res, err := db.ExecContext(ctx, `UPDATE pipeline_runs SET hold_state = ?, hold_by = ?, hold_at = ? WHERE id = ? AND hold_state = 'pending'`,
		state, by, formatTime(now), id)
	if err != nil {
		return false, fmt.Errorf("store: decide pipeline run %q hold: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SetPipelineRunStatus moves a run to status with a reason. started and
// finished, when non-nil, are recorded; existing values are kept otherwise.
func (db *DB) SetPipelineRunStatus(ctx context.Context, id, status, reason string, started, finished *time.Time) error {
	defer db.noteChange(ChangePipelines)
	res, err := db.ExecContext(ctx, `
		UPDATE pipeline_runs SET status = ?, reason = ?,
			started_at = COALESCE(?, started_at), finished_at = COALESCE(?, finished_at)
		WHERE id = ?
	`, status, reason, formatTimePtr(started), formatTimePtr(finished), id)
	if err != nil {
		return fmt.Errorf("store: set pipeline run %q status: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPipelineRunNotFound
	}
	return nil
}

// SetPipelineRunReport records the outcome of the latest status post for a
// run. A blank provider, state or url keeps the value already stored; the
// warning is always replaced so a later success clears an earlier failure.
func (db *DB) SetPipelineRunReport(ctx context.Context, id, provider, state, url, warning string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE pipeline_runs SET
			report_provider = CASE WHEN ? = '' THEN report_provider ELSE ? END,
			report_state = CASE WHEN ? = '' THEN report_state ELSE ? END,
			report_url = CASE WHEN ? = '' THEN report_url ELSE ? END,
			report_warning = ?
		WHERE id = ?
	`, provider, provider, state, state, url, url, warning, id)
	if err != nil {
		return fmt.Errorf("store: set pipeline run %q report: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPipelineRunNotFound
	}
	return nil
}

// RequestPipelineRunCancel flags a non-terminal run for cancellation; the
// executor observes the flag on its next pass.
func (db *DB) RequestPipelineRunCancel(ctx context.Context, id string) error {
	defer db.noteChange(ChangePipelines)
	res, err := db.ExecContext(ctx, `UPDATE pipeline_runs SET cancel_requested = 1 WHERE id = ? AND status IN ('queued', 'running')`, id)
	if err != nil {
		return fmt.Errorf("store: cancel pipeline run %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, gerr := db.GetPipelineRun(ctx, id); gerr != nil {
			return gerr
		}
	}
	return nil
}

// PrunePipelineRuns deletes finished runs beyond the newest keep per
// pipeline and returns how many were removed.
func (db *DB) PrunePipelineRuns(ctx context.Context, keep int) (int64, error) {
	res, err := db.ExecContext(ctx, `
		DELETE FROM pipeline_runs WHERE status IN ('succeeded', 'failed', 'cancelled') AND id IN (
			SELECT id FROM (
				SELECT id, ROW_NUMBER() OVER (PARTITION BY pipeline_id ORDER BY number DESC) AS rn
				FROM pipeline_runs WHERE status IN ('succeeded', 'failed', 'cancelled')
			) WHERE rn > ?
		)
	`, keep)
	if err != nil {
		return 0, fmt.Errorf("store: prune pipeline runs: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
