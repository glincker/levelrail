package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// CloudflareActivityFilter narrows the audit rows behind the Cloudflare hub activity feed.
type CloudflareActivityFilter struct {
	Since, Until time.Time
	// Actor is a case-insensitive substring of the actor name.
	Actor string
	// Action is a case-insensitive substring of the action. Zone is the zone id in the request path.
	// Result is "ok" or "failed"; it is a superset prefilter and the caller still checks each row.
	Action, Zone, Result string
	// ActionLikes and PathLikes OR together to narrow by area; empty means every hub row.
	ActionLikes, PathLikes []string
	Limit                  int
}

// ListCloudflareAuditEntries returns hub audit rows newest first: rows with a cloudflare.* action,
// plus action-less protect writes. Plain GET rows never count as activity.
func (db *DB) ListCloudflareAuditEntries(ctx context.Context, f CloudflareActivityFilter) ([]AuditEntry, error) {
	// ref: c96d56d0fe21
	conds := []string{`(action LIKE 'cloudflare.%' OR (action = '' AND method <> 'GET' AND path LIKE '/api/v1/cloudflare/protect%'))`}
	var args []any
	if !f.Since.IsZero() {
		conds = append(conds, "created_at >= ?")
		args = append(args, FormatAuditTime(f.Since))
	}
	if !f.Until.IsZero() {
		conds = append(conds, "created_at < ?")
		args = append(args, FormatAuditTime(f.Until))
	}
	if f.Actor != "" {
		conds = append(conds, `LOWER(actor_name) LIKE ? ESCAPE '\'`)
		args = append(args, "%"+auditLikeEscaper.Replace(strings.ToLower(f.Actor))+"%")
	}
	conds, args = appendAreaLikes(conds, args, f)
	conds, args = appendActivityNarrowing(conds, args, f)
	q := auditSelectColumns + ` WHERE ` + strings.Join(conds, " AND ") + ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, f.Limit)
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list cloudflare audit entries: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AuditEntry
	for rows.Next() {
		e, err := scanAuditRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// appendActivityNarrowing adds the action, zone and result filters. Action-less rows are matched on
// "method path" because that is the action the feed shows for them.
func appendActivityNarrowing(conds []string, args []any, f CloudflareActivityFilter) ([]string, []any) {
	if f.Action != "" {
		like := "%" + auditLikeEscaper.Replace(strings.ToLower(f.Action)) + "%"
		conds = append(conds, `(LOWER(action) LIKE ? ESCAPE '\' OR (action = '' AND LOWER(method || ' ' || path) LIKE ? ESCAPE '\'))`)
		args = append(args, like, like)
	}
	if f.Zone != "" {
		base := "/api/v1/cloudflare/zones/" + f.Zone
		conds = append(conds, `(path = ? OR path LIKE ? ESCAPE '\')`)
		args = append(args, base, auditLikeEscaper.Replace(base)+"/%")
	}
	switch f.Result {
	case "ok":
		conds = append(conds, "status_code < 400")
	case "failed":
		conds = append(conds, "(status_code >= 400 OR detail LIKE '%failed%')")
	}
	return conds, args
}

func appendAreaLikes(conds []string, args []any, f CloudflareActivityFilter) ([]string, []any) {
	var ors []string
	for _, p := range f.ActionLikes {
		ors = append(ors, `action LIKE ?`)
		args = append(args, p)
	}
	for _, p := range f.PathLikes {
		ors = append(ors, `path LIKE ?`)
		args = append(args, p)
	}
	if len(ors) > 0 {
		conds = append(conds, "("+strings.Join(ors, " OR ")+")")
	}
	return conds, args
}

const auditSelectColumns = `SELECT id, actor_type, actor_id, actor_name, ability, method, path, status_code, remote_addr, created_at, client_kind, agent_name, agent_client, action, on_behalf_of, detail FROM audit_log`

type auditScanner interface{ Scan(dest ...any) error }

func scanAuditRow(r auditScanner) (AuditEntry, error) {
	var e AuditEntry
	if err := r.Scan(&e.ID, &e.ActorType, &e.ActorID, &e.ActorName, &e.Ability, &e.Method, &e.Path, &e.StatusCode, &e.RemoteAddr, &e.CreatedAt, &e.ClientKind, &e.AgentName, &e.AgentClient, &e.Action, &e.OnBehalfOf, &e.Detail); err != nil {
		return e, fmt.Errorf("store: scan audit entry row: %w", err)
	}
	return e, nil
}

// GetAuditEntry returns one audit row; found is false when the id is unknown.
func (db *DB) GetAuditEntry(ctx context.Context, id string) (AuditEntry, bool, error) {
	e, err := scanAuditRow(db.QueryRowContext(ctx, auditSelectColumns+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return AuditEntry{}, false, nil
	}
	if err != nil {
		return AuditEntry{}, false, err
	}
	return e, true, nil
}

// ListHubSyncRuns returns sync runs started inside the window, newest first.
func (db *DB) ListHubSyncRuns(ctx context.Context, sc HubScope, since, until time.Time, limit int) ([]HubSyncRun, error) {
	q, args := `SELECT id, batch_id, kind, started_at, finished_at, status, counts, error FROM hub_sync_runs WHERE org_id = ? AND provider = ?`, []any{sc.Org, sc.Provider}
	if !since.IsZero() {
		q, args = q+` AND started_at >= ?`, append(args, hubNow(since))
	}
	if !until.IsZero() {
		q, args = q+` AND started_at < ?`, append(args, hubNow(until))
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY started_at DESC, id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("store: list cloudflare sync runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []HubSyncRun
	for rows.Next() {
		r, err := scanHubSyncRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetHubSyncRun returns one sync run; found is false when the id is unknown.
func (db *DB) GetHubSyncRun(ctx context.Context, sc HubScope, id string) (HubSyncRun, bool, error) {
	r, err := scanHubSyncRun(db.QueryRowContext(ctx, `SELECT id, batch_id, kind, started_at, finished_at, status, counts, error FROM hub_sync_runs WHERE org_id = ? AND provider = ? AND id = ?`, sc.Org, sc.Provider, id))
	if errors.Is(err, sql.ErrNoRows) {
		return HubSyncRun{}, false, nil
	}
	if err != nil {
		return HubSyncRun{}, false, err
	}
	return r, true, nil
}

func scanHubSyncRun(s auditScanner) (HubSyncRun, error) {
	var r HubSyncRun
	var started, finished, counts string
	if err := s.Scan(&r.ID, &r.BatchID, &r.Kind, &started, &finished, &r.Status, &counts, &r.Error); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return r, err
		}
		return r, fmt.Errorf("store: scan cloudflare sync run: %w", err)
	}
	r.StartedAt, r.FinishedAt = hubParse(started), hubParse(finished)
	r.Counts = map[string]int{}
	_ = json.Unmarshal([]byte(counts), &r.Counts)
	return r, nil
}
