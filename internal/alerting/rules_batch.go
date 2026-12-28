package alerting

import (
	"context"
	"encoding/json"
	"fmt"
)

// ListRulesForResources is ListRulesForResource for many resources in one query.
func (db *DB) ListRulesForResources(ctx context.Context, resourceIDs []string) (map[string][]Rule, error) {
	// ref: baec6a3a7c73
	wanted, err := json.Marshal(resourceIDs)
	if err != nil {
		return nil, fmt.Errorf("alerting: marshal resource ids: %w", err)
	}
	rows, err := db.QueryContext(ctx, ruleSelectColumns+` WHERE r.resource_id IN (SELECT value FROM json_each(?)) ORDER BY r.name`, string(wanted))
	if err != nil {
		return nil, fmt.Errorf("alerting: list rules for resources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]Rule{}
	for rows.Next() {
		r, err := scanRule(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("alerting: scan rule row: %w", err)
		}
		out[r.ResourceID] = append(out[r.ResourceID], *r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate rule rows: %w", err)
	}
	return out, nil
}
