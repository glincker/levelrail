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

// What a failed smoke check does to the release.
const (
	SmokeOnFailureNotify   = "notify"
	SmokeOnFailureRollback = "rollback"
)

// Outcomes of a smoke run. Skipped means the app could not be asked, which
// says nothing about the release.
const (
	SmokePassed  = "passed"
	SmokeFailed  = "failed"
	SmokeSkipped = "skipped"
)

// What started a smoke run.
const (
	SmokeTriggerAuto   = "auto"
	SmokeTriggerManual = "manual"
)

// SmokeCheck is one path of the app, the status set it must answer with and,
// when Contains is set, text the body must hold.
type SmokeCheck struct {
	Path     string `json:"path"`
	Status   string `json:"status"`
	Contains string `json:"contains,omitempty"`
}

// SmokeResult is what one check found.
type SmokeResult struct {
	Path      string `json:"path"`
	Expected  string `json:"expected"`
	Outcome   string `json:"outcome"`
	Code      int    `json:"code,omitempty"`
	Error     string `json:"error,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
}

// DeploySmokeSettings is one app's smoke checks (migrations/3996_deploy_smoke.sql).
// A nil field inherits the platform default.
type DeploySmokeSettings struct {
	ServiceName string
	Enabled     bool
	Checks      []SmokeCheck
	OnFailure   string
	Attempts    *int
	Timeout     *time.Duration
	UpdatedAt   time.Time
}

// DeploySmokeRun is the result of checking one deploy.
type DeploySmokeRun struct {
	DeployAttemptID string
	ServiceName     string
	Trigger         string
	Status          string
	Attempts        int
	Message         string
	Results         []SmokeResult
	FinishedAt      time.Time
}

// GetDeploySmokeSettings returns serviceName's smoke checks, disabled and
// empty when it has none.
func (db *DB) GetDeploySmokeSettings(ctx context.Context, serviceName string) (DeploySmokeSettings, error) {
	var (
		s                 = DeploySmokeSettings{ServiceName: serviceName, OnFailure: SmokeOnFailureNotify}
		checks, updatedAt string
		attempts, timeout sql.NullInt64
	)
	err := db.QueryRowContext(ctx, `
		SELECT enabled, checks, on_failure, attempts, timeout_ms, updated_at
		FROM deploy_smoke_settings WHERE service_name = ?
	`, serviceName).Scan(&s.Enabled, &checks, &s.OnFailure, &attempts, &timeout, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("store: get smoke checks for %q: %w", serviceName, err)
	}
	if err := json.Unmarshal([]byte(checks), &s.Checks); err != nil {
		return s, fmt.Errorf("store: decode smoke checks for %q: %w", serviceName, err)
	}
	s.Attempts, s.Timeout = nullIntPtr(attempts), nullMSPtr(timeout)
	if s.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt); err != nil {
		return s, fmt.Errorf("store: parse smoke checks time for %q: %w", serviceName, err)
	}
	return s, nil
}

// SaveDeploySmokeSettings replaces s.ServiceName's smoke checks.
func (db *DB) SaveDeploySmokeSettings(ctx context.Context, s DeploySmokeSettings) error {
	if s.Checks == nil {
		s.Checks = []SmokeCheck{}
	}
	checks, err := json.Marshal(s.Checks)
	if err != nil {
		return fmt.Errorf("store: encode smoke checks for %q: %w", s.ServiceName, err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO deploy_smoke_settings (service_name, enabled, checks, on_failure, attempts, timeout_ms, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (service_name) DO UPDATE SET
			enabled = excluded.enabled, checks = excluded.checks, on_failure = excluded.on_failure,
			attempts = excluded.attempts, timeout_ms = excluded.timeout_ms, updated_at = excluded.updated_at
	`, s.ServiceName, s.Enabled, string(checks), s.OnFailure, intPtrNull(s.Attempts), msPtrNull(s.Timeout),
		time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: save smoke checks for %q: %w", s.ServiceName, err)
	}
	return nil
}

// RecordSmokeRun stores the result of one run and reports whether it did. The
// first automatic result of a deploy is final; a manual one replaces the last.
func (db *DB) RecordSmokeRun(ctx context.Context, r DeploySmokeRun) (bool, error) {
	results := make([]SmokeResult, len(r.Results))
	for i, res := range r.Results {
		// The error quotes what the app answered, a redirect target included.
		res.Error = secretmask.Mask(res.Error)
		results[i] = res
	}
	raw, err := json.Marshal(results)
	if err != nil {
		return false, fmt.Errorf("store: encode smoke run for %q: %w", r.DeployAttemptID, err)
	}
	defer db.noteChange(ChangeDeploys)
	onConflict := "DO NOTHING"
	if r.Trigger == SmokeTriggerManual {
		onConflict = `DO UPDATE SET status = excluded.status, attempts = excluded.attempts, message = excluded.message,
			results = excluded.results, finished_at = excluded.finished_at`
	}
	out, err := db.ExecContext(ctx, `
		INSERT INTO deploy_smoke_runs (deploy_attempt_id, trigger_kind, service_name, status, attempts, message, results, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (deploy_attempt_id, trigger_kind) `+onConflict,
		r.DeployAttemptID, r.Trigger, r.ServiceName, r.Status, r.Attempts, secretmask.Mask(r.Message), string(raw),
		r.FinishedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, fmt.Errorf("store: record smoke run for %q: %w", r.DeployAttemptID, err)
	}
	n, err := out.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: record smoke run for %q: rows affected: %w", r.DeployAttemptID, err)
	}
	return n > 0, nil
}

// ListSmokeRuns returns the results stored for one deploy, automatic first.
func (db *DB) ListSmokeRuns(ctx context.Context, attemptID string) ([]DeploySmokeRun, error) {
	return db.querySmokeRuns(ctx, "list smoke runs for "+attemptID, `
		SELECT deploy_attempt_id, trigger_kind, service_name, status, attempts, message, results, finished_at
		FROM deploy_smoke_runs WHERE deploy_attempt_id = ? ORDER BY trigger_kind
	`, attemptID)
}

// ListCurrentReleaseSmokeRuns returns, per service, the smoke runs of its newest
// succeeded attempt, in one query so the attention feed does not read per app.
func (db *DB) ListCurrentReleaseSmokeRuns(ctx context.Context) (map[string][]DeploySmokeRun, error) {
	runs, err := db.querySmokeRuns(ctx, "list current release smoke runs", `
		SELECT r.deploy_attempt_id, r.trigger_kind, r.service_name, r.status, r.attempts, r.message, r.results, r.finished_at
		FROM deploy_smoke_runs r WHERE r.deploy_attempt_id = (
			SELECT a.id FROM deploy_attempts a WHERE a.service_name = r.service_name AND a.status = ?
			ORDER BY a.started_at DESC, a.id DESC LIMIT 1)
		ORDER BY r.service_name, r.trigger_kind
	`, DeployAttemptStatusSucceeded)
	if err != nil {
		return nil, err
	}
	out := map[string][]DeploySmokeRun{}
	for _, r := range runs {
		out[r.ServiceName] = append(out[r.ServiceName], r)
	}
	return out, nil
}

func (db *DB) querySmokeRuns(ctx context.Context, what, query string, args ...any) ([]DeploySmokeRun, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %s: %w", what, err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeploySmokeRun
	for rows.Next() {
		var (
			r                 DeploySmokeRun
			results, finished string
		)
		if err := rows.Scan(&r.DeployAttemptID, &r.Trigger, &r.ServiceName, &r.Status, &r.Attempts, &r.Message, &results, &finished); err != nil {
			return nil, fmt.Errorf("store: scan smoke run: %w", err)
		}
		if err := json.Unmarshal([]byte(results), &r.Results); err != nil {
			return nil, fmt.Errorf("store: decode smoke run for %q: %w", r.DeployAttemptID, err)
		}
		if r.FinishedAt, err = time.Parse(time.RFC3339Nano, finished); err != nil {
			return nil, fmt.Errorf("store: parse smoke run time: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
