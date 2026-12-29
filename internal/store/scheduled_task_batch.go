package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// ListScheduledTaskGuardsForService is GetScheduledTaskGuards for every job of an app.
func (db *DB) ListScheduledTaskGuardsForService(ctx context.Context, serviceName string) (map[string]ScheduledTaskGuards, error) {
	// ref: b791d28a2e97
	rows, err := db.reader().QueryContext(ctx, `SELECT id, alert_on_failure, keep_runs, keep_days FROM scheduled_tasks WHERE service_name = ?`, serviceName)
	if err != nil {
		return nil, fmt.Errorf("store: list scheduled task guards for %q: %w", serviceName, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]ScheduledTaskGuards{}
	for rows.Next() {
		var id string
		var g ScheduledTaskGuards
		var alert int
		if err := rows.Scan(&id, &alert, &g.KeepRuns, &g.KeepDays); err != nil {
			return nil, fmt.Errorf("store: list scheduled task guards for %q: %w", serviceName, err)
		}
		g.AlertOnFailure = alert != 0
		out[id] = g
	}
	return out, rows.Err()
}

// ListScheduledTaskHTTPForService maps job ID to HTTP target for an app. A row
// whose headers do not decode is left out, as the single read refuses it.
func (db *DB) ListScheduledTaskHTTPForService(ctx context.Context, serviceName string) (map[string]ScheduledTaskHTTP, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT h.task_id, h.method, h.path, h.body, h.background, h.headers
		FROM scheduled_task_http h JOIN scheduled_tasks t ON t.id = h.task_id
		WHERE t.service_name = ?`, serviceName)
	if err != nil {
		return nil, fmt.Errorf("store: list scheduled task http for %q: %w", serviceName, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]ScheduledTaskHTTP{}
	for rows.Next() {
		var h ScheduledTaskHTTP
		var bg int
		var headers string
		if err := rows.Scan(&h.TaskID, &h.Method, &h.Path, &h.Body, &bg, &headers); err != nil {
			return nil, fmt.Errorf("store: list scheduled task http for %q: %w", serviceName, err)
		}
		h.Background = bg != 0
		if headers != "" && json.Unmarshal([]byte(headers), &h.Headers) != nil {
			continue
		}
		out[h.TaskID] = h
	}
	return out, rows.Err()
}
