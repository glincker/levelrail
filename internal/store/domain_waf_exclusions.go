package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// SetDomainWAFExclusions replaces the rule ids turned off on a domain that already has a WAF row.
func (db *DB) SetDomainWAFExclusions(ctx context.Context, domain string, ids []int) error {
	// ref: 72979daca17c
	if ids == nil {
		ids = []int{}
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("store: encode waf exclusions: %w", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE domain_waf SET excluded_rule_ids = ? WHERE domain = ?`, string(b), domain); err != nil {
		return fmt.Errorf("store: set waf exclusions: %w", err)
	}
	return nil
}

func decodeRuleIDs(raw string) ([]int, error) {
	var ids []int
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("store: decode waf exclusions: %w", err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return ids, nil
}
