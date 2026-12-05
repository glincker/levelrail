package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// IncidentWindow selects rows with Since <= time < Until. Apps nil means every app.
type IncidentWindow struct {
	Since, Until time.Time
	Apps         []string
	Limit        int
}

// IncidentDeploy is the safe subset of a deploy attempt: no image, error text or config snapshot.
type IncidentDeploy struct {
	ID, App, Status, Source, CommitSHA, Branch string
	At                                         time.Time
}

func (w IncidentWindow) appFilter(column string, args []any) (string, []any, error) {
	// ref: e596a7946bd6
	if w.Apps == nil {
		return "", args, nil
	}
	b, err := json.Marshal(w.Apps)
	if err != nil {
		return "", nil, fmt.Errorf("store: marshal incident apps: %w", err)
	}
	return " AND " + column + " IN (SELECT value FROM json_each(?))", append(args, string(b)), nil
}

// ListIncidentDeploys returns deploy attempts started in w, newest first, from the read pool.
func (db *DB) ListIncidentDeploys(ctx context.Context, w IncidentWindow) ([]IncidentDeploy, error) {
	// started_at has a variable fraction width: the second-wide text bounds use the index, julianday is exact.
	const coarse = "2006-01-02T15:04:05"
	args := []any{w.Since.UTC().Add(-time.Second).Format(coarse), w.Until.UTC().Add(2 * time.Second).Format(coarse),
		w.Since.UTC().Format(time.RFC3339Nano), w.Until.UTC().Format(time.RFC3339Nano)}
	filter, args, err := w.appFilter("service_name", args)
	if err != nil {
		return nil, err
	}
	rows, err := db.reader().QueryContext(ctx, `SELECT id, service_name, status, source, commit_sha, branch, started_at FROM deploy_attempts
		WHERE started_at >= ? AND started_at < ? AND julianday(started_at) >= julianday(?) AND julianday(started_at) < julianday(?)`+
		filter+` ORDER BY started_at DESC, id DESC LIMIT ?`, append(args, w.Limit)...)
	if err != nil {
		return nil, fmt.Errorf("store: list incident deploys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []IncidentDeploy
	for rows.Next() {
		var d IncidentDeploy
		var at string
		if err := rows.Scan(&d.ID, &d.App, &d.Status, &d.Source, &d.CommitSHA, &d.Branch, &at); err != nil {
			return nil, fmt.Errorf("store: scan incident deploy: %w", err)
		}
		if d.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, fmt.Errorf("store: parse incident deploy time: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate incident deploys: %w", err)
	}
	return out, nil
}

// ListIncidentRestarts returns recorded app restart events in w, newest first, from the read pool.
func (db *DB) ListIncidentRestarts(ctx context.Context, w IncidentWindow) ([]AppEvent, error) {
	args := []any{AppEventRestart, w.Since.UTC().Format(appEventTimeFormat), w.Until.UTC().Format(appEventTimeFormat)}
	filter, args, err := w.appFilter("app_name", args)
	if err != nil {
		return nil, err
	}
	rows, err := db.reader().QueryContext(ctx, `SELECT id, app_name, actor, title, created_at FROM app_events
		WHERE kind = ? AND created_at >= ? AND created_at < ?`+filter+` ORDER BY created_at DESC, id DESC LIMIT ?`, append(args, w.Limit)...)
	if err != nil {
		return nil, fmt.Errorf("store: list incident restarts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppEvent
	for rows.Next() {
		e := AppEvent{Kind: AppEventRestart}
		var at string
		if err := rows.Scan(&e.ID, &e.AppName, &e.Actor, &e.Title, &at); err != nil {
			return nil, fmt.Errorf("store: scan incident restart: %w", err)
		}
		if e.CreatedAt, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, fmt.Errorf("store: parse incident restart time: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate incident restarts: %w", err)
	}
	return out, nil
}

// ListIncidentAuditChanges returns successful non-read requests in w, newest first, from the read pool.
// Apps is ignored: only callers who may read the whole audit log reach this.
func (db *DB) ListIncidentAuditChanges(ctx context.Context, w IncidentWindow) ([]AuditEntry, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT id, actor_type, actor_name, method, path, status_code, action, created_at FROM audit_log
		WHERE created_at >= ? AND created_at < ? AND method NOT IN ('GET', 'HEAD', 'OPTIONS') AND status_code < 400
		ORDER BY created_at DESC LIMIT ?`, FormatAuditTime(w.Since), FormatAuditTime(w.Until), w.Limit)
	if err != nil {
		return nil, fmt.Errorf("store: list incident audit changes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.ActorType, &e.ActorName, &e.Method, &e.Path, &e.StatusCode, &e.Action, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan incident audit change: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate incident audit changes: %w", err)
	}
	return out, nil
}
