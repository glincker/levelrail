package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrFeatureFlagNotFound is returned by GetFeatureFlag, GetFeatureFlagByKey,
// UpdateFeatureFlag, and DeleteFeatureFlag when id/key doesn't match any
// row.
var ErrFeatureFlagNotFound = errors.New("store: feature flag not found")

// FeatureFlag is a boolean (plus an optional gradual rollout percentage)
// an app's own code reads live at runtime, never baked into a container
// at create time. See migrations/0065_feature_flags.sql for why Key is
// globally unique rather than scoped to ServiceName.
type FeatureFlag struct {
	ID                string
	Key               string
	Name              string
	Description       string
	ServiceName       string
	Enabled           bool
	RolloutPercentage int
	CreatedAt         time.Time
	UpdatedAt         time.Time
	// Environments overrides Enabled for a named environment.
	Environments map[string]bool
	Rules        []FeatureFlagRule
}

// Rule operators, FeatureFlagRule.Operator's valid values.
const (
	FeatureFlagOperatorEquals = "equals"
	FeatureFlagOperatorIn     = "in"
)

// FeatureFlagRule turns a flag on for a caller whose attribute matches one of Values.
type FeatureFlagRule struct {
	Attribute string   `json:"attribute"`
	Operator  string   `json:"operator"`
	Values    []string `json:"values"`
}

// FeatureFlagTargeting is an update's targeting change: a nil field keeps the saved value.
type FeatureFlagTargeting struct {
	Environments map[string]bool
	Rules        []FeatureFlagRule
}

// SaveFeatureFlag inserts a new feature flag row. ID is minted by the
// caller (internal/api), the same "generate before the INSERT" pattern
// SaveScheduledTask's own doc comment establishes.
func (db *DB) SaveFeatureFlag(ctx context.Context, f FeatureFlag) error {
	environments, rules, err := encodeFeatureFlagTargeting(FeatureFlagTargeting{Environments: f.Environments, Rules: f.Rules})
	if err != nil {
		return fmt.Errorf("store: save feature flag %q: %w", f.ID, err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO feature_flags (id, key, name, description, service_name, enabled, rollout_percentage, created_at, updated_at, environment_values, rules)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE(?, '{}'), COALESCE(?, '[]'))
	`, f.ID, f.Key, f.Name, f.Description, f.ServiceName, f.Enabled, f.RolloutPercentage, formatTime(f.CreatedAt), formatTime(f.UpdatedAt), environments, rules)
	if err != nil {
		return fmt.Errorf("store: save feature flag %q: %w", f.ID, err)
	}
	return nil
}

// GetFeatureFlag returns the feature flag with this ID, or
// ErrFeatureFlagNotFound.
func (db *DB) GetFeatureFlag(ctx context.Context, id string) (FeatureFlag, error) {
	row := db.QueryRowContext(ctx, `
		SELECT id, key, name, description, service_name, enabled, rollout_percentage, created_at, updated_at, environment_values, rules
		FROM feature_flags
		WHERE id = ?
	`, id)
	f, err := scanFeatureFlag(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return FeatureFlag{}, ErrFeatureFlagNotFound
	}
	if err != nil {
		return FeatureFlag{}, fmt.Errorf("store: get feature flag %q: %w", id, err)
	}
	return *f, nil
}

// GetFeatureFlagByKey returns the feature flag with this Key, or
// ErrFeatureFlagNotFound. This is what handleEvaluateFeatureFlag looks up
// by, since the evaluate endpoint's URL carries no app name (see this
// table's own migration comment).
func (db *DB) GetFeatureFlagByKey(ctx context.Context, key string) (FeatureFlag, error) {
	row := db.QueryRowContext(ctx, `
		SELECT id, key, name, description, service_name, enabled, rollout_percentage, created_at, updated_at, environment_values, rules
		FROM feature_flags
		WHERE key = ?
	`, key)
	f, err := scanFeatureFlag(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return FeatureFlag{}, ErrFeatureFlagNotFound
	}
	if err != nil {
		return FeatureFlag{}, fmt.Errorf("store: get feature flag by key %q: %w", key, err)
	}
	return *f, nil
}

// ListFeatureFlagsForService returns every feature flag owned by
// serviceName, oldest first, the same creation-order convention
// ListScheduledTasksForService already uses.
func (db *DB) ListFeatureFlagsForService(ctx context.Context, serviceName string) ([]FeatureFlag, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, key, name, description, service_name, enabled, rollout_percentage, created_at, updated_at, environment_values, rules
		FROM feature_flags
		WHERE service_name = ?
		ORDER BY created_at
	`, serviceName)
	if err != nil {
		return nil, fmt.Errorf("store: list feature flags for %q: %w", serviceName, err)
	}
	return scanFeatureFlags(rows)
}

// UpdateFeatureFlag replaces name/description/enabled/rollout_percentage
// for an existing row: a full-replace contract, the same shape
// UpdateScheduledTask uses. It never touches Key or ServiceName (an
// existing flag cannot be reassigned to a different key or app; delete
// and recreate instead). Targeting is kept unless given. Returns
// ErrFeatureFlagNotFound if id doesn't exist.
func (db *DB) UpdateFeatureFlag(ctx context.Context, id, name, description string, enabled bool, rolloutPercentage int, updatedAt time.Time, targeting ...FeatureFlagTargeting) error {
	var change FeatureFlagTargeting
	if len(targeting) > 0 {
		change = targeting[0]
	}
	environments, rules, err := encodeFeatureFlagTargeting(change)
	if err != nil {
		return fmt.Errorf("store: update feature flag %q: %w", id, err)
	}
	res, err := db.ExecContext(ctx, `
		UPDATE feature_flags
		SET name = ?, description = ?, enabled = ?, rollout_percentage = ?, updated_at = ?,
			environment_values = COALESCE(?, environment_values), rules = COALESCE(?, rules)
		WHERE id = ?
	`, name, description, enabled, rolloutPercentage, formatTime(updatedAt), environments, rules, id)
	if err != nil {
		return fmt.Errorf("store: update feature flag %q: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrFeatureFlagNotFound, "update feature flag %q", id)
}

// DeleteFeatureFlag removes a feature flag row. Returns
// ErrFeatureFlagNotFound if id doesn't exist.
func (db *DB) DeleteFeatureFlag(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM feature_flags WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete feature flag %q: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrFeatureFlagNotFound, "delete feature flag %q", id)
}

func scanFeatureFlags(rows *sql.Rows) ([]FeatureFlag, error) {
	defer func() {
		_ = rows.Close()
	}()

	var out []FeatureFlag
	for rows.Next() {
		f, err := scanFeatureFlag(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan feature flag row: %w", err)
		}
		out = append(out, *f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate feature flag rows: %w", err)
	}
	return out, nil
}

func scanFeatureFlag(scan func(dest ...any) error) (*FeatureFlag, error) {
	var (
		f                    FeatureFlag
		enabled              int
		createdAt, updatedAt string
		environments, rules  string
	)
	if err := scan(&f.ID, &f.Key, &f.Name, &f.Description, &f.ServiceName, &enabled, &f.RolloutPercentage, &createdAt, &updatedAt, &environments, &rules); err != nil {
		return nil, err
	}
	f.Enabled = enabled != 0

	var err error
	f.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	f.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}
	if err := json.Unmarshal([]byte(environments), &f.Environments); err != nil {
		return nil, fmt.Errorf("parse environment_values: %w", err)
	}
	if err := json.Unmarshal([]byte(rules), &f.Rules); err != nil {
		return nil, fmt.Errorf("parse rules: %w", err)
	}
	if len(f.Environments) == 0 {
		f.Environments = nil
	}
	if len(f.Rules) == 0 {
		f.Rules = nil
	}
	return &f, nil
}

// encodeFeatureFlagTargeting returns a nil argument for a nil field, so SQL COALESCE keeps the column.
func encodeFeatureFlagTargeting(t FeatureFlagTargeting) (environments, rules any, err error) {
	if t.Environments != nil {
		b, err := json.Marshal(t.Environments)
		if err != nil {
			return nil, nil, fmt.Errorf("encode environments: %w", err)
		}
		environments = string(b)
	}
	if t.Rules != nil {
		b, err := json.Marshal(t.Rules)
		if err != nil {
			return nil, nil, fmt.Errorf("encode rules: %w", err)
		}
		rules = string(b)
	}
	return environments, rules, nil
}
