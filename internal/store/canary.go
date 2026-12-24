package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/spec"
)

// CanaryServiceSuffix marks the hidden clone service that runs a canary.
const CanaryServiceSuffix = spec.CanaryNameSuffix

// CanaryServiceName returns the hidden service name that runs serviceName's canary.
func CanaryServiceName(serviceName string) string { return serviceName + CanaryServiceSuffix }

// IsCanaryService reports whether name is a hidden canary clone.
func IsCanaryService(name string) bool { return strings.HasSuffix(name, CanaryServiceSuffix) }

// CanaryRelease is an app's in-flight canary (migrations/0378_canary_releases.sql).
// A release with Stages is staged: the canary reconciler walks Weight through
// Stages and rolls back on a breach. Without Stages the operator drives Weight.
type CanaryRelease struct {
	ServiceName   string
	CanaryService string
	Image         string
	Weight        int
	CreatedAt     time.Time
	Stages        []int
	// PauseSecs is the hold per stage: 0 uses IntervalSecs, CanaryManualPause waits for an operator.
	PauseSecs    []int
	StageIndex   int
	IntervalSecs int
	MaxErrorRate float64
	MaxP95Ratio  float64
	StatusReason string
	// GitRef and CommitSHA are set when the image was built from the app's git source; BaseImage is
	// the release the app ran when the canary started.
	GitRef    string
	CommitSHA string
	BaseImage string
}

// Staged reports whether the canary reconciler owns this release's weight.
func (c CanaryRelease) Staged() bool { return len(c.Stages) > 0 }

// CanaryPolicy is an app's saved canary defaults, written from app.yaml.
type CanaryPolicy struct {
	ServiceName  string
	Stages       []int
	PauseSecs    []int
	IntervalSecs int
	MaxErrorRate float64
	MaxP95Ratio  float64
}

// CanaryManualPause is the PauseSecs value for a stage an operator must advance.
const CanaryManualPause = -1

// Canary outcomes recorded in CanaryOutcome.Outcome.
const (
	CanaryOutcomePromoted   = "promoted"
	CanaryOutcomeAborted    = "aborted"
	CanaryOutcomeRolledBack = "rolled_back"
	// CanaryOutcomeBuildFailed means no canary started, its Image is the git ref.
	CanaryOutcomeBuildFailed = "build_failed"
)

// CanaryOutcome is how an app's last canary ended.
type CanaryOutcome struct {
	ServiceName string
	Outcome     string
	Reason      string
	Image       string
	At          time.Time
}

// joinStages writes "10@300,50@manual,100"; the pause part is optional, so
// plain stage lists keep their old stored form.
func joinStages(stages, pauses []int) string {
	parts := make([]string, len(stages))
	for i, s := range stages {
		parts[i] = strconv.Itoa(s)
		if i < len(pauses) && pauses[i] != 0 {
			if pauses[i] == CanaryManualPause {
				parts[i] += "@manual"
			} else {
				parts[i] += "@" + strconv.Itoa(pauses[i])
			}
		}
	}
	return strings.Join(parts, ",")
}

func splitStages(v string) (stages, pauses []int) {
	if v == "" {
		return nil, nil
	}
	hasPause := false
	for _, p := range strings.Split(v, ",") {
		w, pause, _ := strings.Cut(strings.TrimSpace(p), "@")
		n, err := strconv.Atoi(w)
		if err != nil {
			continue
		}
		secs := 0
		if pause == "manual" {
			secs = CanaryManualPause
		} else if pn, perr := strconv.Atoi(pause); perr == nil {
			secs = pn
		}
		hasPause = hasPause || secs != 0
		stages, pauses = append(stages, n), append(pauses, secs)
	}
	if !hasPause {
		pauses = nil
	}
	return stages, pauses
}

// SetCanaryRelease creates or replaces serviceName's canary row.
func (db *DB) SetCanaryRelease(ctx context.Context, c CanaryRelease) error {
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO canary_releases (service_name, canary_service, image, weight, created_at, stages, stage_index, interval_secs, max_error_rate, max_p95_ratio, status_reason, git_ref, commit_sha, base_image)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(service_name) DO UPDATE SET canary_service = excluded.canary_service, image = excluded.image, weight = excluded.weight,
			stages = excluded.stages, stage_index = excluded.stage_index, interval_secs = excluded.interval_secs,
			max_error_rate = excluded.max_error_rate, max_p95_ratio = excluded.max_p95_ratio, status_reason = excluded.status_reason,
			git_ref = excluded.git_ref, commit_sha = excluded.commit_sha, base_image = excluded.base_image
	`, c.ServiceName, c.CanaryService, c.Image, c.Weight, c.CreatedAt.UTC().Format(time.RFC3339),
		joinStages(c.Stages, c.PauseSecs), c.StageIndex, c.IntervalSecs, c.MaxErrorRate, c.MaxP95Ratio, c.StatusReason, c.GitRef, c.CommitSHA, c.BaseImage)
	if err != nil {
		return fmt.Errorf("store: set canary release for %q: %w", c.ServiceName, err)
	}
	return nil
}

// SetCanaryStatusReason rewrites only the reason of a live canary at the given stage, so a concurrent weight or stage change is never overwritten.
func (db *DB) SetCanaryStatusReason(ctx context.Context, service, image string, stageIndex int, reason string) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE canary_releases SET status_reason = ? WHERE service_name = ? AND image = ? AND stage_index = ? AND weight > 0`,
		reason, service, image, stageIndex)
	if err != nil {
		return false, fmt.Errorf("store: set canary reason for %q: %w", service, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// AdvanceCanaryStage moves a canary to the next stage only if it is still at the stage and weight the caller read, so a concurrent pause or step wins.
func (db *DB) AdvanceCanaryStage(ctx context.Context, service, image string, fromStage, fromWeight, toStage, toWeight int) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE canary_releases SET stage_index = ?, weight = ?, status_reason = '' WHERE service_name = ? AND image = ? AND stage_index = ? AND weight = ?`,
		toStage, toWeight, service, image, fromStage, fromWeight)
	if err != nil {
		return false, fmt.Errorf("store: advance canary stage for %q: %w", service, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

const canaryColumns = `service_name, canary_service, image, weight, created_at, stages, stage_index, interval_secs, max_error_rate, max_p95_ratio, status_reason, git_ref, commit_sha, base_image`

type canaryScanner interface{ Scan(dest ...any) error }

func scanCanary(row canaryScanner) (CanaryRelease, error) {
	var c CanaryRelease
	var created, stages string
	if err := row.Scan(&c.ServiceName, &c.CanaryService, &c.Image, &c.Weight, &created, &stages, &c.StageIndex, &c.IntervalSecs, &c.MaxErrorRate, &c.MaxP95Ratio, &c.StatusReason, &c.GitRef, &c.CommitSHA, &c.BaseImage); err != nil {
		return CanaryRelease{}, err
	}
	t, err := time.Parse(time.RFC3339, created)
	if err != nil {
		return CanaryRelease{}, err
	}
	c.CreatedAt = t
	c.Stages, c.PauseSecs = splitStages(stages)
	return c, nil
}

// GetCanaryRelease returns serviceName's canary and whether one exists.
func (db *DB) GetCanaryRelease(ctx context.Context, serviceName string) (CanaryRelease, bool, error) {
	c, err := scanCanary(db.QueryRowContext(ctx, `SELECT `+canaryColumns+` FROM canary_releases WHERE service_name = ?`, serviceName))
	if errors.Is(err, sql.ErrNoRows) {
		return CanaryRelease{}, false, nil
	}
	if err != nil {
		return CanaryRelease{}, false, fmt.Errorf("store: get canary release for %q: %w", serviceName, err)
	}
	return c, true, nil
}

// DeleteCanaryRelease removes serviceName's canary row; a missing row is not an error.
func (db *DB) DeleteCanaryRelease(ctx context.Context, serviceName string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM canary_releases WHERE service_name = ?`, serviceName); err != nil {
		return fmt.Errorf("store: delete canary release for %q: %w", serviceName, err)
	}
	return nil
}

// ListCanaryReleases returns every in-flight canary.
func (db *DB) ListCanaryReleases(ctx context.Context) ([]CanaryRelease, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+canaryColumns+` FROM canary_releases ORDER BY service_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list canary releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []CanaryRelease
	for rows.Next() {
		c, err := scanCanary(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list canary releases: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetCanaryPolicy saves serviceName's canary defaults.
func (db *DB) SetCanaryPolicy(ctx context.Context, p CanaryPolicy) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO canary_policies (service_name, stages, interval_secs, max_error_rate, max_p95_ratio) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(service_name) DO UPDATE SET stages = excluded.stages, interval_secs = excluded.interval_secs,
			max_error_rate = excluded.max_error_rate, max_p95_ratio = excluded.max_p95_ratio
	`, p.ServiceName, joinStages(p.Stages, p.PauseSecs), p.IntervalSecs, p.MaxErrorRate, p.MaxP95Ratio)
	if err != nil {
		return fmt.Errorf("store: set canary policy for %q: %w", p.ServiceName, err)
	}
	return nil
}

// GetCanaryPolicy returns serviceName's saved canary defaults and whether any exist.
func (db *DB) GetCanaryPolicy(ctx context.Context, serviceName string) (CanaryPolicy, bool, error) {
	var p CanaryPolicy
	var stages string
	err := db.QueryRowContext(ctx, `
		SELECT service_name, stages, interval_secs, max_error_rate, max_p95_ratio FROM canary_policies WHERE service_name = ?
	`, serviceName).Scan(&p.ServiceName, &stages, &p.IntervalSecs, &p.MaxErrorRate, &p.MaxP95Ratio)
	if errors.Is(err, sql.ErrNoRows) {
		return CanaryPolicy{}, false, nil
	}
	if err != nil {
		return CanaryPolicy{}, false, fmt.Errorf("store: get canary policy for %q: %w", serviceName, err)
	}
	p.Stages, p.PauseSecs = splitStages(stages)
	return p, true, nil
}

// DeleteCanaryPolicy removes serviceName's canary defaults; a missing row is not an error.
func (db *DB) DeleteCanaryPolicy(ctx context.Context, serviceName string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM canary_policies WHERE service_name = ?`, serviceName); err != nil {
		return fmt.Errorf("store: delete canary policy for %q: %w", serviceName, err)
	}
	return nil
}

// SetCanaryOutcome records how serviceName's last canary ended.
func (db *DB) SetCanaryOutcome(ctx context.Context, o CanaryOutcome) error {
	if o.At.IsZero() {
		o.At = time.Now()
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO canary_outcomes (service_name, outcome, reason, image, at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(service_name) DO UPDATE SET outcome = excluded.outcome, reason = excluded.reason, image = excluded.image, at = excluded.at
	`, o.ServiceName, o.Outcome, o.Reason, o.Image, o.At.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: set canary outcome for %q: %w", o.ServiceName, err)
	}
	return nil
}

// GetCanaryOutcome returns serviceName's last canary outcome and whether one exists.
func (db *DB) GetCanaryOutcome(ctx context.Context, serviceName string) (CanaryOutcome, bool, error) {
	var o CanaryOutcome
	var at string
	err := db.QueryRowContext(ctx, `
		SELECT service_name, outcome, reason, image, at FROM canary_outcomes WHERE service_name = ?
	`, serviceName).Scan(&o.ServiceName, &o.Outcome, &o.Reason, &o.Image, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return CanaryOutcome{}, false, nil
	}
	if err != nil {
		return CanaryOutcome{}, false, fmt.Errorf("store: get canary outcome for %q: %w", serviceName, err)
	}
	if o.At, err = time.Parse(time.RFC3339, at); err != nil {
		return CanaryOutcome{}, false, fmt.Errorf("store: get canary outcome for %q: %w", serviceName, err)
	}
	return o, true, nil
}
