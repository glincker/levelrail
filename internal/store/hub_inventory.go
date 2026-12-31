package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// HubScope is the org and provider every inventory query is limited to.
type HubScope struct {
	Org      string
	Provider string
}

// Drift states and owners of a cached Cloudflare object.
const (
	HubManagedLevelrail = "levelrail"
	HubManagedExternal  = "external"
	HubDriftNone        = "none"
	HubDriftChanged     = "changed"
	HubDriftDeleted     = "deleted"
	HubDriftIgnored     = "ignored"
	// HubDriftOpen is a list filter: changed or deleted, not yet resolved.
	HubDriftOpen = "open"
)

// Sync run states.
const (
	HubSyncRunning = "running"
	HubSyncSuccess = "success"
	HubSyncPartial = "partial"
	HubSyncError   = "error"
)

// ErrHubInventoryNotFound means no cached object matches.
var ErrHubInventoryNotFound = errors.New("store: cloudflare inventory item not found")

// hubVolatileKeys change without anyone editing the object, so they never count as drift.
var hubVolatileKeys = map[string]bool{"modified_on": true, "status": true, "connections": true, "conns_active_at": true, "conns_inactive_at": true}

// HubInventoryItem is one cached Cloudflare object.
type HubInventoryItem struct {
	Kind         string          `json:"kind"`
	ExternalID   string          `json:"external_id"`
	ZoneID       string          `json:"zone_id"`
	Name         string          `json:"name"`
	Data         json.RawMessage `json:"data"`
	Etag         string          `json:"-"`
	ManagedBy    string          `json:"managed_by"`
	FirstSeenAt  time.Time       `json:"first_seen_at"`
	LastSyncedAt time.Time       `json:"last_synced_at"`
	DriftState   string          `json:"drift_state"`
	DriftBefore  json.RawMessage `json:"drift_before,omitempty"`
	DriftAfter   json.RawMessage `json:"drift_after,omitempty"`
}

// HubInventoryInput is one object as the remote returned it. Marked is true when the object carries
// the Levelrail marker in its comment or tags.
type HubInventoryInput struct {
	Kind, ExternalID, ZoneID, Name, Etag string
	Data                                 map[string]any
	Marked                               bool
}

// HubInventoryFilter narrows a list. Empty fields match everything.
type HubInventoryFilter struct {
	Kind, Zone, ManagedBy, Drift, Q string
	Limit, Offset                   int
}

// HubSyncRun is one kind's sync attempt.
type HubSyncRun struct {
	ID         string         `json:"id"`
	BatchID    string         `json:"batch_id"`
	Kind       string         `json:"kind"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt time.Time      `json:"finished_at,omitzero"`
	Status     string         `json:"status"`
	Counts     map[string]int `json:"counts"`
	Error      string         `json:"error,omitempty"`
}

// HubSyncCounts is what one applied sync did.
type HubSyncCounts struct {
	Seen, Added, Changed, Drifted, Deleted int
}

func hubNow(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func hubParse(s string) time.Time {
	// ref: 49301d790ed0
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// NewHubID returns a short random id for runs and batches.
func NewHubID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// HubVolatileKey reports a field that changes without an edit, so diffs and drift skip it.
func HubVolatileKey(k string) bool { return hubVolatileKeys[k] }

func hubStable(raw string) map[string]any {
	// ref: 3a1f0c6d9e42
	m := map[string]any{}
	_ = json.Unmarshal([]byte(raw), &m)
	for k := range hubVolatileKeys {
		delete(m, k)
	}
	return m
}

// hubNormalize round trips through JSON so numbers and nested values compare the same way.
func hubNormalize(m map[string]any) (string, map[string]any) {
	b, _ := json.Marshal(m)
	return string(b), hubStable(string(b))
}

type hubRow struct {
	item                HubInventoryItem
	data, before, after string
}

const hubCols = `kind, external_id, zone_id, name, data, etag, managed_by, first_seen_at, last_synced_at, drift_state, drift_before, drift_after`

func scanHub(sc interface{ Scan(...any) error }) (hubRow, error) {
	var r hubRow
	var first, last string
	err := sc.Scan(&r.item.Kind, &r.item.ExternalID, &r.item.ZoneID, &r.item.Name, &r.data, &r.item.Etag, &r.item.ManagedBy, &first, &last, &r.item.DriftState, &r.before, &r.after)
	if err != nil {
		return r, err
	}
	r.item.Data = json.RawMessage(r.data)
	if r.before != "" {
		r.item.DriftBefore = json.RawMessage(r.before)
	}
	if r.after != "" {
		r.item.DriftAfter = json.RawMessage(r.after)
	}
	r.item.FirstSeenAt, r.item.LastSyncedAt = hubParse(first), hubParse(last)
	return r, nil
}

// ApplyHubSync upserts what the remote returned for one kind and flags drift on managed objects.
// covered lists the zones whose objects were fully fetched; nil means the whole kind was.
// Rows in the covered scope that the remote no longer has are removed, or marked deleted when managed.
func (db *DB) ApplyHubSync(ctx context.Context, sc HubScope, kind string, items []HubInventoryInput, covered []string, now time.Time) (HubSyncCounts, error) {
	var c HubSyncCounts
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stamp := hubNow(now)
	seen := make(map[string]bool, len(items))
	for _, in := range items {
		seen[in.ExternalID] = true
		c.Seen++
		raw, stable := hubNormalize(in.Data)
		var owned int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hub_managed WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, sc.Org, sc.Provider, kind, in.ExternalID).Scan(&owned); err != nil {
			return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
		}
		row, err := scanHub(tx.QueryRowContext(ctx, `SELECT `+hubCols+` FROM hub_inventory WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, sc.Org, sc.Provider, kind, in.ExternalID))
		if errors.Is(err, sql.ErrNoRows) {
			owner := HubManagedExternal
			if in.Marked || owned > 0 {
				owner = HubManagedLevelrail
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO hub_inventory (org_id, provider, kind, external_id, zone_id, name, data, etag, managed_by, first_seen_at, last_synced_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, sc.Org, sc.Provider, kind, in.ExternalID, in.ZoneID, in.Name, raw, in.Etag, owner, stamp, stamp); err != nil {
				return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
			}
			c.Added++
			continue
		}
		if err != nil {
			return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
		}
		managed := in.Marked || owned > 0 || row.item.ManagedBy == HubManagedLevelrail
		owner := HubManagedExternal
		if managed {
			owner = HubManagedLevelrail
		}
		state, before, after := HubDriftNone, "", ""
		if managed {
			baseline := row.data
			if row.item.DriftState != HubDriftNone && row.before != "" {
				baseline = row.before
			}
			if !reflect.DeepEqual(hubStable(baseline), stable) {
				state = HubDriftChanged
				if row.item.DriftState == HubDriftIgnored {
					state = HubDriftIgnored
				}
				before, after = baseline, raw
				c.Drifted++
			}
		}
		if in.Etag != "" && in.Etag == row.item.Etag && state == row.item.DriftState && owner == row.item.ManagedBy {
			if _, err := tx.ExecContext(ctx, `UPDATE hub_inventory SET last_synced_at = ? WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, stamp, sc.Org, sc.Provider, kind, in.ExternalID); err != nil {
				return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
			}
			continue
		}
		c.Changed++
		if _, err := tx.ExecContext(ctx, `UPDATE hub_inventory SET zone_id = ?, name = ?, data = ?, etag = ?, managed_by = ?, last_synced_at = ?, drift_state = ?, drift_before = ?, drift_after = ?
			WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, in.ZoneID, in.Name, raw, in.Etag, owner, stamp, state, before, after, sc.Org, sc.Provider, kind, in.ExternalID); err != nil {
			return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+hubCols+` FROM hub_inventory WHERE org_id = ? AND provider = ? AND kind = ?`, sc.Org, sc.Provider, kind)
	if err != nil {
		return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
	}
	var gone []hubRow
	inScope := func(zone string) bool {
		if covered == nil {
			return true
		}
		for _, z := range covered {
			if z == zone {
				return true
			}
		}
		return false
	}
	for rows.Next() {
		r, err := scanHub(rows)
		if err != nil {
			_ = rows.Close()
			return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
		}
		if !seen[r.item.ExternalID] && inScope(r.item.ZoneID) {
			gone = append(gone, r)
		}
	}
	if err := closeRows(rows); err != nil {
		return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
	}
	for _, r := range gone {
		if r.item.ManagedBy != HubManagedLevelrail {
			if _, err := tx.ExecContext(ctx, `DELETE FROM hub_inventory WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, sc.Org, sc.Provider, kind, r.item.ExternalID); err != nil {
				return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
			}
			continue
		}
		if r.item.DriftState == HubDriftDeleted {
			continue
		}
		before := r.data
		if r.item.DriftState != HubDriftNone && r.before != "" {
			before = r.before
		}
		state := HubDriftDeleted
		if r.item.DriftState == HubDriftIgnored {
			state = HubDriftIgnored
		}
		c.Deleted++
		if _, err := tx.ExecContext(ctx, `UPDATE hub_inventory SET drift_state = ?, drift_before = ?, drift_after = '', last_synced_at = ? WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`,
			state, before, stamp, sc.Org, sc.Provider, kind, r.item.ExternalID); err != nil {
			return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return c, fmt.Errorf("store: apply cloudflare sync: %w", err)
	}
	return c, nil
}

// ListHubInventory returns one page of cached objects and the total matching the filter.
func (db *DB) ListHubInventory(ctx context.Context, sc HubScope, f HubInventoryFilter) ([]HubInventoryItem, int, error) {
	where, args := []string{"org_id = ? AND provider = ?"}, []any{sc.Org, sc.Provider}
	add := func(cond string, v any) { where, args = append(where, cond), append(args, v) }
	if f.Kind != "" {
		add("kind = ?", f.Kind)
	}
	if f.Zone != "" {
		add("zone_id = ?", f.Zone)
	}
	if f.ManagedBy != "" {
		add("managed_by = ?", f.ManagedBy)
	}
	switch f.Drift {
	case "":
	case HubDriftOpen:
		where = append(where, "drift_state IN ('changed', 'deleted')")
	default:
		add("drift_state = ?", f.Drift)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		add("name LIKE ? ESCAPE '\\'", "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)+"%")
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM hub_inventory WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("store: count cloudflare inventory: %w", err)
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := db.QueryContext(ctx, `SELECT `+hubCols+` FROM hub_inventory WHERE `+cond+` ORDER BY kind, name, external_id LIMIT ? OFFSET ?`, append(args, limit, max(f.Offset, 0))...)
	if err != nil {
		return nil, 0, fmt.Errorf("store: list cloudflare inventory: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []HubInventoryItem{}
	for rows.Next() {
		r, err := scanHub(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("store: list cloudflare inventory: %w", err)
		}
		out = append(out, r.item)
	}
	return out, total, rows.Err()
}

// GetHubInventory returns one cached object.
func (db *DB) GetHubInventory(ctx context.Context, sc HubScope, kind, id string) (HubInventoryItem, error) {
	r, err := scanHub(db.QueryRowContext(ctx, `SELECT `+hubCols+` FROM hub_inventory WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, sc.Org, sc.Provider, kind, id))
	if errors.Is(err, sql.ErrNoRows) {
		return HubInventoryItem{}, ErrHubInventoryNotFound
	}
	if err != nil {
		return HubInventoryItem{}, fmt.Errorf("store: get cloudflare inventory: %w", err)
	}
	return r.item, nil
}

// HubKindCount is the cached count of one kind and, for tunnels, how many report healthy.
type HubKindCount struct {
	Total   int
	Healthy int
}

// HubInventoryCounts returns the count per kind and the number of open drift items.
func (db *DB) HubInventoryCounts(ctx context.Context, sc HubScope) (map[string]HubKindCount, int, error) {
	rows, err := db.QueryContext(ctx, `SELECT kind, COUNT(*), COALESCE(SUM(CASE WHEN json_extract(data, '$.status') = 'healthy' THEN 1 ELSE 0 END), 0)
		FROM hub_inventory WHERE org_id = ? AND provider = ? GROUP BY kind`, sc.Org, sc.Provider)
	if err != nil {
		return nil, 0, fmt.Errorf("store: count cloudflare inventory: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]HubKindCount{}
	for rows.Next() {
		var k string
		var c HubKindCount
		if err := rows.Scan(&k, &c.Total, &c.Healthy); err != nil {
			return nil, 0, fmt.Errorf("store: count cloudflare inventory: %w", err)
		}
		out[k] = c
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var drift int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM hub_inventory WHERE org_id = ? AND provider = ? AND drift_state IN ('changed', 'deleted')`, sc.Org, sc.Provider).Scan(&drift); err != nil {
		return nil, 0, fmt.Errorf("store: count cloudflare drift: %w", err)
	}
	return out, drift, nil
}

// AdoptHubDrift accepts the remote as the new baseline and marks the object managed. A deleted
// object is forgotten instead.
func (db *DB) AdoptHubDrift(ctx context.Context, sc HubScope, kind, id string, now time.Time) error {
	it, err := db.GetHubInventory(ctx, sc, kind, id)
	if err != nil {
		return err
	}
	if it.DriftState == HubDriftDeleted {
		if _, err := db.ExecContext(ctx, `DELETE FROM hub_inventory WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, sc.Org, sc.Provider, kind, id); err != nil {
			return fmt.Errorf("store: adopt cloudflare drift: %w", err)
		}
		_, err := db.ExecContext(ctx, `DELETE FROM hub_managed WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, sc.Org, sc.Provider, kind, id)
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE hub_inventory SET drift_state = 'none', drift_before = '', drift_after = '', managed_by = 'levelrail' WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, sc.Org, sc.Provider, kind, id); err != nil {
		return fmt.Errorf("store: adopt cloudflare drift: %w", err)
	}
	return db.MarkHubManaged(ctx, sc, kind, id, now)
}

// IgnoreHubDrift keeps the object listed but stops reporting its drift.
func (db *DB) IgnoreHubDrift(ctx context.Context, sc HubScope, kind, id string) error {
	res, err := db.ExecContext(ctx, `UPDATE hub_inventory SET drift_state = 'ignored' WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ? AND drift_state IN ('changed', 'deleted', 'ignored')`, sc.Org, sc.Provider, kind, id)
	if err != nil {
		return fmt.Errorf("store: ignore cloudflare drift: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrHubInventoryNotFound
	}
	return nil
}

// ClearHubDrift records a successful revert: the remote now matches the baseline again.
func (db *DB) ClearHubDrift(ctx context.Context, sc HubScope, kind, id string) error {
	_, err := db.ExecContext(ctx, `UPDATE hub_inventory SET data = CASE WHEN drift_before != '' THEN drift_before ELSE data END, drift_state = 'none', drift_before = '', drift_after = ''
		WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, sc.Org, sc.Provider, kind, id)
	if err != nil {
		return fmt.Errorf("store: clear cloudflare drift: %w", err)
	}
	return nil
}

// MarkHubManaged records that Levelrail owns an object.
func (db *DB) MarkHubManaged(ctx context.Context, sc HubScope, kind, id string, now time.Time) error {
	_, err := db.ExecContext(ctx, `INSERT INTO hub_managed (org_id, provider, kind, external_id, created_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT (org_id, provider, kind, external_id) DO NOTHING`, sc.Org, sc.Provider, kind, id, hubNow(now))
	if err != nil {
		return fmt.Errorf("store: mark cloudflare managed: %w", err)
	}
	return nil
}

// HubOwnership implements the console Ownership interface for one org.
type HubOwnership struct {
	DB    *DB
	Scope HubScope
}

// IsOwned reports whether Levelrail created or adopted the object.
func (o HubOwnership) IsOwned(ctx context.Context, resource, id string) (bool, error) {
	var n int
	if err := o.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM hub_managed WHERE org_id = ? AND provider = ? AND kind = ? AND external_id = ?`, o.Scope.Org, o.Scope.Provider, resource, id).Scan(&n); err != nil {
		return false, fmt.Errorf("store: cloudflare ownership: %w", err)
	}
	return n > 0, nil
}

// MarkOwned records ownership after Levelrail creates an object.
func (o HubOwnership) MarkOwned(ctx context.Context, resource, id string) error {
	return o.DB.MarkHubManaged(ctx, o.Scope, resource, id, time.Now())
}

// StartHubSyncRun opens a run row for one kind.
func (db *DB) StartHubSyncRun(ctx context.Context, sc HubScope, batch, kind string, now time.Time) (string, error) {
	id := NewHubID()
	_, err := db.ExecContext(ctx, `INSERT INTO hub_sync_runs (id, batch_id, org_id, provider, kind, started_at) VALUES (?, ?, ?, ?, ?, ?)`, id, batch, sc.Org, sc.Provider, kind, hubNow(now))
	if err != nil {
		return "", fmt.Errorf("store: start cloudflare sync run: %w", err)
	}
	return id, nil
}

// FinishHubSyncRun closes a run with its status, counts and an error text that holds no secret.
func (db *DB) FinishHubSyncRun(ctx context.Context, id, status string, counts map[string]int, errText string, now time.Time) error {
	b, _ := json.Marshal(counts)
	_, err := db.ExecContext(ctx, `UPDATE hub_sync_runs SET finished_at = ?, status = ?, counts = ?, error = ? WHERE id = ?`, hubNow(now), status, string(b), errText, id)
	if err != nil {
		return fmt.Errorf("store: finish cloudflare sync run: %w", err)
	}
	return nil
}

// LatestHubSyncRuns returns the newest run of each kind and the last time anything synced.
func (db *DB) LatestHubSyncRuns(ctx context.Context, sc HubScope) ([]HubSyncRun, time.Time, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, batch_id, kind, started_at, finished_at, status, counts, error FROM hub_sync_runs r
		WHERE org_id = ? AND provider = ? AND started_at = (SELECT MAX(started_at) FROM hub_sync_runs WHERE org_id = r.org_id AND provider = r.provider AND kind = r.kind) ORDER BY kind`, sc.Org, sc.Provider)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("store: latest cloudflare sync runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []HubSyncRun{}
	for rows.Next() {
		var r HubSyncRun
		var started, finished, counts string
		if err := rows.Scan(&r.ID, &r.BatchID, &r.Kind, &started, &finished, &r.Status, &counts, &r.Error); err != nil {
			return nil, time.Time{}, fmt.Errorf("store: latest cloudflare sync runs: %w", err)
		}
		r.StartedAt, r.FinishedAt = hubParse(started), hubParse(finished)
		r.Counts = map[string]int{}
		_ = json.Unmarshal([]byte(counts), &r.Counts)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, time.Time{}, err
	}
	last, err := db.LastHubSyncAt(ctx, sc, "")
	return out, last, err
}

// LastHubSyncAt is the newest finished successful or partial run, for one kind or any when kind is empty.
func (db *DB) LastHubSyncAt(ctx context.Context, sc HubScope, kind string) (time.Time, error) {
	q, args := `SELECT COALESCE(MAX(finished_at), '') FROM hub_sync_runs WHERE org_id = ? AND provider = ? AND status IN ('success', 'partial')`, []any{sc.Org, sc.Provider}
	if kind != "" {
		q, args = q+` AND kind = ?`, append(args, kind)
	}
	var s string
	if err := db.QueryRowContext(ctx, q, args...).Scan(&s); err != nil {
		return time.Time{}, fmt.Errorf("store: last cloudflare sync: %w", err)
	}
	return hubParse(s), nil
}
