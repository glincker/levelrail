package alerting

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// cpuStateStore is optional on a RuleStore; without it CPU cooldowns live only in memory.
type cpuStateStore interface {
	LoadCPUState(ctx context.Context, ruleID string) (map[string]CPUSubjectState, error)
	SaveCPUState(ctx context.Context, ruleID string, states map[string]CPUSubjectState) error
}

// LoadCPUState returns nil when nothing was saved for the rule.
func (db *DB) LoadCPUState(ctx context.Context, ruleID string) (map[string]CPUSubjectState, error) {
	// ref: c2d5c9e4910c
	var raw string
	err := db.QueryRowContext(ctx, `SELECT cpu_state FROM alert_rules WHERE id = ?`, ruleID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && raw == "") {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("alerting: load cpu state for rule %q: %w", ruleID, err)
	}
	var states map[string]CPUSubjectState
	if err := json.Unmarshal([]byte(raw), &states); err != nil {
		return nil, fmt.Errorf("alerting: decode cpu state for rule %q: %w", ruleID, err)
	}
	return states, nil
}

// SaveCPUState replaces the rule's saved CPU state.
func (db *DB) SaveCPUState(ctx context.Context, ruleID string, states map[string]CPUSubjectState) error {
	raw, err := json.Marshal(states)
	if err != nil {
		return fmt.Errorf("alerting: encode cpu state for rule %q: %w", ruleID, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE alert_rules SET cpu_state = ? WHERE id = ?`, string(raw), ruleID); err != nil {
		return fmt.Errorf("alerting: save cpu state for rule %q: %w", ruleID, err)
	}
	return nil
}
