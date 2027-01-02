package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// parkedSettingTables lists the per-domain settings tables a park keeps, in
// restore order (the auth gate row must exist before its access rules).
var parkedSettingTables = []string{
	"domain_waf",
	"domain_client_certs",
	"domain_tls_cert",
	"domain_basic_auth",
	"domain_auth_gate",
	"gate_access_rules",
	"domain_maintenance",
	"domain_redirect",
	"domain_error_page",
	"domain_search_visibility",
	"domain_traffic_policies",
	"domain_limits",
	"domain_tuning",
	"domain_reach",
	"domain_key_gates",
	"domain_api_keys",
}

var settingColumnName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

type parkedSettingsSnapshot struct {
	// Team owned the domain when it was parked. Its keys stay live only when that team takes it back.
	Team   string                      `json:"team,omitempty"`
	Tables map[string][]map[string]any `json:"tables"`
}

// snapshotDomainSettingsTx reads every settings row for domain. Password and
// key material live in the secrets store keyed by domain, so only references
// and hashes already held in these tables are copied.
func snapshotDomainSettingsTx(ctx context.Context, tx *sql.Tx, domain string) (string, error) {
	snap := parkedSettingsSnapshot{Tables: map[string][]map[string]any{}}
	for _, table := range parkedSettingTables {
		rows, err := snapshotTableTx(ctx, tx, table, domain)
		if err != nil {
			return "", err
		}
		if len(rows) > 0 {
			snap.Tables[table] = rows
		}
	}
	if len(snap.Tables) == 0 {
		return "", nil
	}
	var team sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT team_id FROM service_domains WHERE domain = ?`, domain).Scan(&team); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("store: team of parked domain %q: %w", domain, err)
	}
	snap.Team = team.String
	enc, err := json.Marshal(snap)
	if err != nil {
		return "", fmt.Errorf("store: encode settings snapshot for %q: %w", domain, err)
	}
	return string(enc), nil
}

// snapshotTableTx reads domain's rows of one settings table as column maps.
func snapshotTableTx(ctx context.Context, tx *sql.Tx, table, domain string) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `SELECT * FROM `+table+` WHERE domain = ?`, domain) //nolint:gosec // table is from the fixed parkedSettingTables list
	if err != nil {
		return nil, fmt.Errorf("store: snapshot %s for %q: %w", table, domain, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("store: snapshot %s columns: %w", table, err)
	}
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("store: snapshot %s scan: %w", table, err)
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				row[c] = string(b)
				continue
			}
			row[c] = vals[i]
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: snapshot %s rows: %w", table, err)
	}
	return out, nil
}

// restoreDomainSettingsTx writes a snapshot back for a domain whose
// service_domains row already exists. It returns the table names restored.
func restoreDomainSettingsTx(ctx context.Context, tx *sql.Tx, domain, raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var snap parkedSettingsSnapshot
	if err := dec.Decode(&snap); err != nil {
		return nil, fmt.Errorf("store: decode settings snapshot for %q: %w", domain, err)
	}
	var restored []string
	for _, table := range parkedSettingTables {
		rows := snap.Tables[table]
		if len(rows) == 0 {
			continue
		}
		for _, row := range rows {
			cols := make([]string, 0, len(row))
			for c := range row {
				if !settingColumnName.MatchString(c) {
					return nil, fmt.Errorf("store: settings snapshot for %q has bad column %q", domain, c)
				}
				cols = append(cols, c)
			}
			sort.Strings(cols)
			args := make([]any, len(cols))
			for i, c := range cols {
				args[i] = snapshotArg(row[c])
				if c == "domain" {
					args[i] = domain
				}
			}
			q := `INSERT OR REPLACE INTO ` + table + ` (` + strings.Join(cols, ", ") + `) VALUES (?` + strings.Repeat(", ?", len(cols)-1) + `)` //nolint:gosec // table is fixed and columns match settingColumnName
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return nil, fmt.Errorf("store: restore %s for %q: %w", table, domain, err)
			}
		}
		restored = append(restored, table)
	}
	if err := revokeKeysOfOtherTeamTx(ctx, tx, domain, snap.Team); err != nil {
		return nil, err
	}
	if err := clearWAFExclusionsOfOtherTeamTx(ctx, tx, domain, snap.Team); err != nil {
		return nil, err
	}
	return restored, nil
}

// clearWAFExclusionsOfOtherTeamTx drops the rule exclusions of domain unless team, which chose them,
// owns the domain now. An unknown team counts as another one.
func clearWAFExclusionsOfOtherTeamTx(ctx context.Context, tx *sql.Tx, domain, team string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE domain_waf SET excluded_rule_ids = '[]' WHERE domain = ?
		AND NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = ? AND team_id = ? AND team_id <> '')`,
		domain, domain, team); err != nil {
		return fmt.Errorf("store: clear waf exclusions of %q: %w", domain, err)
	}
	return nil
}

// revokeKeysOfOtherTeamTx revokes the live keys of domain unless team, which handed them out, owns
// the domain now. An unknown team counts as another one. The gate stays, so the domain fails closed.
func revokeKeysOfOtherTeamTx(ctx context.Context, tx *sql.Tx, domain, team string) error {
	now := formatTime(time.Now())
	if _, err := tx.ExecContext(ctx, revokeOtherTeamKeysSQL,
		now, domain, now, domain, team); err != nil {
		return fmt.Errorf("store: revoke keys of %q: %w", domain, err)
	}
	return nil
}

const revokeOtherTeamKeysSQL = `UPDATE domain_api_keys SET revoked_at = ? WHERE domain = ? AND ` + unrevokedKeySQL + `
	AND NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = ? AND team_id = ? AND team_id <> '')`

// A rotated key in its grace period has a future revoked_at and still works.
const unrevokedKeySQL = `(revoked_at = '' OR julianday(revoked_at) > julianday(?))`

// revokeKeysOfMovingAppsTx revokes the keys on domains of the apps matched by apps, a condition on
// service_name, that are about to leave their team for team. Call it before the domains are retagged.
func revokeKeysOfMovingAppsTx(ctx context.Context, tx *sql.Tx, team, apps string, appArg any) error {
	now := formatTime(time.Now())
	//nolint:gosec // apps is a fixed condition
	if _, err := tx.ExecContext(ctx, `UPDATE domain_api_keys SET revoked_at = ? WHERE `+unrevokedKeySQL+`
		AND domain IN (SELECT domain FROM service_domains WHERE team_id <> ? AND `+apps+`)`,
		now, now, team, appArg); err != nil {
		return fmt.Errorf("store: revoke keys of moved apps: %w", err)
	}
	return nil
}

func snapshotArg(v any) any {
	n, ok := v.(json.Number)
	if !ok {
		return v
	}
	if i, err := n.Int64(); err == nil {
		return i
	}
	if f, err := n.Float64(); err == nil {
		return f
	}
	return n.String()
}
