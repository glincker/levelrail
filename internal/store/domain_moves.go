package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// DomainMove is one stored move job. Record is the caller's JSON and never leaves the server as is.
type DomainMove struct {
	ID        string
	From      string
	To        string
	Status    string
	Record    []byte
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ErrDomainMoveNotFound reports an unknown move id.
var ErrDomainMoveNotFound = errors.New("store: domain move not found")

const domainMoveColumns = `id, from_domain, to_domain, status, record, created_at, updated_at`

// SaveDomainMove inserts or updates one move.
func (db *DB) SaveDomainMove(ctx context.Context, m DomainMove) error {
	// ref: 7a94a092e056
	_, err := db.ExecContext(ctx, `INSERT INTO domain_moves (`+domainMoveColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET status = excluded.status, record = excluded.record, updated_at = excluded.updated_at`,
		m.ID, m.From, m.To, m.Status, string(m.Record), m.CreatedAt.UTC().Format(time.RFC3339Nano), m.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: save domain move %q: %w", m.ID, err)
	}
	return nil
}

func scanDomainMove(row interface{ Scan(...any) error }) (DomainMove, error) {
	var m DomainMove
	var record, created, updated string
	if err := row.Scan(&m.ID, &m.From, &m.To, &m.Status, &record, &created, &updated); err != nil {
		return m, err
	}
	m.Record = []byte(record)
	m.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	m.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return m, nil
}

// GetDomainMove returns one move, or ErrDomainMoveNotFound.
func (db *DB) GetDomainMove(ctx context.Context, id string) (DomainMove, error) {
	m, err := scanDomainMove(db.QueryRowContext(ctx, `SELECT `+domainMoveColumns+` FROM domain_moves WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrDomainMoveNotFound
	}
	if err != nil {
		return m, fmt.Errorf("store: get domain move %q: %w", id, err)
	}
	return m, nil
}

// ListDomainMoves returns the newest moves first.
func (db *DB) ListDomainMoves(ctx context.Context, limit int) ([]DomainMove, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+domainMoveColumns+` FROM domain_moves ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list domain moves: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []DomainMove{}
	for rows.Next() {
		m, err := scanDomainMove(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan domain move: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate domain moves: %w", err)
	}
	return out, nil
}

// domainMoveTimeLayout is fixed width so stored times compare as text.
const domainMoveTimeLayout = "2006-01-02T15:04:05.000000000Z"

// SaveDomainMoveValues keeps the sealed values a move wrote in app.
func (db *DB) SaveDomainMoveValues(ctx context.Context, moveID, app string, before, after []byte, at time.Time) error {
	_, err := db.ExecContext(ctx, `INSERT INTO domain_move_values (move_id, app, before_sealed, after_sealed, saved_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (move_id, app) DO UPDATE SET before_sealed = excluded.before_sealed, after_sealed = excluded.after_sealed, saved_at = excluded.saved_at`,
		moveID, app, before, after, at.UTC().Format(domainMoveTimeLayout))
	if err != nil {
		return fmt.Errorf("store: save values of domain move %q for %q: %w", moveID, app, err)
	}
	return nil
}

// GetDomainMoveValues returns the sealed values a move wrote in app; found is false once they are gone.
func (db *DB) GetDomainMoveValues(ctx context.Context, moveID, app string) (before, after []byte, found bool, err error) {
	err = db.QueryRowContext(ctx, `SELECT before_sealed, after_sealed FROM domain_move_values WHERE move_id = ? AND app = ?`, moveID, app).Scan(&before, &after)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("store: get values of domain move %q for %q: %w", moveID, app, err)
	}
	return before, after, true, nil
}

// DeleteDomainMoveValues drops what a move kept for app.
func (db *DB) DeleteDomainMoveValues(ctx context.Context, moveID, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM domain_move_values WHERE move_id = ? AND app = ?`, moveID, app); err != nil {
		return fmt.Errorf("store: delete values of domain move %q for %q: %w", moveID, app, err)
	}
	return nil
}

// PruneDomainMoveValues drops the values saved before cutoff.
func (db *DB) PruneDomainMoveValues(ctx context.Context, cutoff time.Time) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM domain_move_values WHERE saved_at < ?`, cutoff.UTC().Format(domainMoveTimeLayout)); err != nil {
		return fmt.Errorf("store: prune domain move values: %w", err)
	}
	return nil
}

// movedSettingTables is what follows a host to its new name. A redirect and an uploaded certificate stay.
// Keys stay too: a key belongs to one host, so the new one is gated until it gets its own.
var movedSettingTables = append(slices.DeleteFunc(slices.Clone(parkedSettingTables), func(t string) bool {
	return t == "domain_redirect" || t == "domain_tls_cert" || t == "domain_api_keys"
}), "domain_acme_challenge")

// settingVolatileColumns differ between two hosts with the same protection.
var settingVolatileColumns = []string{"domain", "updated_at", "created_at", "requested_at", "detected_mode", "reason", "detected_at"}

// DomainSettings reads the settings that would follow domain, without the columns that name it or
// change on their own, so two hosts with equal protection read equal.
func (db *DB) DomainSettings(ctx context.Context, domain string) (map[string][]map[string]any, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: domain settings of %q: %w", domain, err)
	}
	defer func() { _ = tx.Rollback() }()
	out := map[string][]map[string]any{}
	for _, table := range movedSettingTables {
		rows, err := snapshotTableTx(ctx, tx, table, domain)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			for _, c := range settingVolatileColumns {
				delete(row, c)
			}
		}
		// Detection alone is not a setting.
		if table == "domain_reach" {
			rows = slices.DeleteFunc(rows, func(r map[string]any) bool { v, _ := r["override_mode"].(string); return v == "" })
		}
		if len(rows) > 0 {
			slices.SortFunc(rows, func(a, b map[string]any) int {
				x, _ := json.Marshal(a)
				y, _ := json.Marshal(b)
				return strings.Compare(string(x), string(y))
			})
			out[table] = rows
		}
	}
	return out, nil
}

// DomainSettingsCopy makes the next domain edit give each new host the settings of an old one.
type DomainSettingsCopy struct {
	// From maps a new host to the host whose settings it takes.
	From map[string]string
	// Reach holds the reach mode to pin on a new host.
	Reach map[string]string
}

type domainSettingsCopyKey struct{}

// WithDomainSettingsCopy marks ctx so EditServiceDomains copies settings in the transaction that adds the
// host: the proxy never sees the new name without its protection.
func WithDomainSettingsCopy(ctx context.Context, c DomainSettingsCopy) context.Context {
	return context.WithValue(ctx, domainSettingsCopyKey{}, c)
}

func copyDomainSettingsTx(ctx context.Context, tx *sql.Tx, added []string) error {
	c, ok := ctx.Value(domainSettingsCopyKey{}).(DomainSettingsCopy)
	if !ok {
		return nil
	}
	for _, host := range added {
		from := c.From[host]
		if from == "" {
			continue
		}
		snap := parkedSettingsSnapshot{Tables: map[string][]map[string]any{}}
		for _, table := range movedSettingTables {
			rows, err := snapshotTableTx(ctx, tx, table, from)
			if err != nil {
				return err
			}
			if len(rows) > 0 {
				snap.Tables[table] = rows
			}
		}
		for _, table := range movedSettingTables {
			for _, row := range snap.Tables[table] {
				if err := insertSettingRowTx(ctx, tx, table, host, row); err != nil {
					return err
				}
			}
		}
		if mode := c.Reach[host]; mode != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO domain_reach (domain, override_mode, updated_at) VALUES (?, ?, ?)
				ON CONFLICT(domain) DO UPDATE SET override_mode = excluded.override_mode, updated_at = excluded.updated_at`,
				host, mode, time.Now().UTC().Format(time.RFC3339)); err != nil {
				return fmt.Errorf("store: set reach of %q: %w", host, err)
			}
		}
	}
	return nil
}

func insertSettingRowTx(ctx context.Context, tx *sql.Tx, table, domain string, row map[string]any) error {
	cols := make([]string, 0, len(row))
	for c := range row {
		if !settingColumnName.MatchString(c) {
			return fmt.Errorf("store: settings of %q have bad column %q", domain, c)
		}
		cols = append(cols, c)
	}
	slices.Sort(cols)
	args := make([]any, len(cols))
	for i, c := range cols {
		args[i] = row[c]
		if c == "domain" {
			args[i] = domain
		}
	}
	q := `INSERT OR REPLACE INTO ` + table + ` (` + strings.Join(cols, ", ") + `) VALUES (?` + strings.Repeat(", ?", len(cols)-1) + `)` //nolint:gosec // table is fixed and columns match settingColumnName
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("store: copy %s to %q: %w", table, domain, err)
	}
	return nil
}

// ActiveHubProtectedHosts lists hosts a provider access rule still protects, which cannot be copied.
func (db *DB) ActiveHubProtectedHosts(ctx context.Context) ([]string, error) {
	args := make([]any, len(HubProtectActiveStates))
	for i, s := range HubProtectActiveStates {
		args[i] = s
	}
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT hostname FROM hub_protect_rollouts WHERE state IN (?`+strings.Repeat(", ?", len(args)-1)+`)`, args...) //nolint:gosec // only placeholders are joined
	if err != nil {
		return nil, fmt.Errorf("store: list provider protected hosts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, fmt.Errorf("store: scan provider protected host: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate provider protected hosts: %w", err)
	}
	return out, nil
}
