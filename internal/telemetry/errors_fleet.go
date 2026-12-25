package telemetry

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// fleetResourceChunk keeps one query under SQLite's bound variable limit.
const fleetResourceChunk = 400

// FleetErrorFilter narrows ListFleetErrorIssues to the resources the caller may read.
type FleetErrorFilter struct {
	ResourceIDs []string
	Status      string
	Since       time.Time
	// OnlyNew keeps issues first seen since Since; OnlyReturned keeps regressions.
	OnlyNew      bool
	OnlyReturned bool
	Text         string
	Limit        int
}

// FleetErrorIssue is one issue plus the resource it belongs to.
type FleetErrorIssue struct {
	ResourceID string
	ErrorIssue
}

// ListFleetErrorIssues returns issues of the listed resources only, most recently
// seen first. The resources are part of the query, so the limit applies after access.
func (db *DB) ListFleetErrorIssues(ctx context.Context, f FleetErrorFilter) ([]FleetErrorIssue, error) {
	// ref: 7d913502ea5b
	if f.Limit <= 0 || len(f.ResourceIDs) == 0 {
		return nil, nil
	}
	var out []FleetErrorIssue
	for chunk := range slices.Chunk(f.ResourceIDs, fleetResourceChunk) {
		rows, err := db.listFleetChunk(ctx, chunk, f)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	slices.SortStableFunc(out, func(a, b FleetErrorIssue) int {
		switch {
		case a.LastSeenNs > b.LastSeenNs:
			return -1
		case a.LastSeenNs < b.LastSeenNs:
			return 1
		}
		return strings.Compare(a.ResourceID+"/"+a.Fingerprint, b.ResourceID+"/"+b.Fingerprint)
	})
	if len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (db *DB) listFleetChunk(ctx context.Context, ids []string, f FleetErrorFilter) ([]FleetErrorIssue, error) {
	var since int64
	if !f.Since.IsZero() {
		since = f.Since.UnixNano()
	}
	// Only fixed fragments and placeholders are concatenated; every value is bound.
	//nolint:gosec // no value is concatenated
	query := `SELECT resource_id, ` + errorIssueCols + ` FROM error_issues
		WHERE resource_id IN (?` + strings.Repeat(",?", len(ids)-1) + `) AND last_seen_ns >= ?`
	args := make([]any, 0, len(ids)+5)
	for _, id := range ids {
		args = append(args, id)
	}
	args = append(args, since)
	if f.Status != "" {
		query += ` AND status = ?`
		args = append(args, f.Status)
	}
	if f.OnlyNew {
		query += ` AND first_seen_ns >= ?`
		args = append(args, since)
	}
	if f.OnlyReturned {
		query += ` AND regressed = 1`
	}
	if f.Text != "" {
		query += ` AND instr(lower(title), lower(?)) > 0`
		args = append(args, f.Text)
	}
	query += ` ORDER BY last_seen_ns DESC LIMIT ?`
	args = append(args, f.Limit)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("telemetry: list fleet error issues: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []FleetErrorIssue
	for rows.Next() {
		var row FleetErrorIssue
		var deploy sql.NullString
		var reg int
		if err := rows.Scan(&row.ResourceID, &row.Fingerprint, &row.Title, &row.Level, &row.FirstSeenNs, &row.LastSeenNs,
			&row.Count, &row.LastRelease, &deploy, &row.Status, &reg); err != nil {
			return nil, fmt.Errorf("telemetry: scan fleet error issue: %w", err)
		}
		row.LastDeployID = deploy.String
		row.Regressed = reg != 0
		out = append(out, row)
	}
	return out, rows.Err()
}

// MoveErrorIssueStatus changes an issue's status only while it still has from.
// current is the status found when nothing moved.
func (db *DB) MoveErrorIssueStatus(ctx context.Context, resourceID, fingerprint, from, to string) (current string, moved bool, err error) {
	res, err := db.ExecContext(ctx, `UPDATE error_issues SET status = ?, regressed = 0
		WHERE resource_id = ? AND fingerprint = ? AND status = ?`, to, resourceID, fingerprint, from)
	if err != nil {
		return "", false, fmt.Errorf("telemetry: move error issue status: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", false, fmt.Errorf("telemetry: move error issue rows: %w", err)
	}
	if n > 0 {
		return to, true, nil
	}
	err = db.QueryRowContext(ctx, `SELECT status FROM error_issues WHERE resource_id = ? AND fingerprint = ?`,
		resourceID, fingerprint).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNoErrorIssue
	}
	if err != nil {
		return "", false, fmt.Errorf("telemetry: load error issue status: %w", err)
	}
	return current, false, nil
}

// GetErrorIssueHead returns an issue's title and status without reading its events.
func (db *DB) GetErrorIssueHead(ctx context.Context, resourceID, fingerprint string) (title, status string, err error) {
	err = db.QueryRowContext(ctx, `SELECT title, status FROM error_issues WHERE resource_id = ? AND fingerprint = ?`,
		resourceID, fingerprint).Scan(&title, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNoErrorIssue
	}
	if err != nil {
		return "", "", fmt.Errorf("telemetry: get error issue head: %w", err)
	}
	return title, status, nil
}
