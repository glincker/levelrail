package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Kinds of unused invites a person can leave open.
const (
	OffboardInstanceInvite = "instance_invite"
	OffboardTeamInvite     = "team_invite"
	OffboardNodeJoin       = "node_join"
)

// OffboardingRow names one record tied to a person. It never carries a credential or a hash.
type OffboardingRow struct {
	Kind string
	ID   string
	Name string
	// Target is the app or database it acts on, or the team of a team invite.
	Target string
	// ViaToken is the API token it runs with, empty when it runs as the person.
	ViaToken string
}

// ListOffboardingAutomations returns enabled automations that run as userID or with one of tokenIDs.
// Rows saved before their table recorded a principal hold an empty one and are not returned.
func (db *DB) ListOffboardingAutomations(ctx context.Context, userID string, tokenIDs []string) ([]OffboardingRow, error) {
	// ref: b57d83890964
	ids, err := json.Marshal(nonNilSlice(tokenIDs))
	if err != nil {
		return nil, fmt.Errorf("store: offboarding automations: marshal ids: %w", err)
	}
	return db.offboardingRows(ctx, "automations", `
		WITH held(kind, id, name, target, ptype, pid) AS (
			SELECT 'pipeline', id, name, CASE WHEN scope = 'app' THEN app_name ELSE '' END, grant_type, grant_id FROM pipelines WHERE enabled = 1
			UNION ALL
			SELECT 'database_sql_schedule', id, name, database_name, principal_type, principal_id FROM database_sql_schedules WHERE enabled = 1
			UNION ALL
			SELECT 'database_query_watch', w.id, COALESCE(q.name, ''), w.database_name, w.principal_type, w.principal_id
			FROM database_query_watches w LEFT JOIN database_saved_queries q ON q.id = w.saved_query_id WHERE w.enabled = 1
			UNION ALL
			SELECT 'sleep_schedule', id, name, '', principal_type, principal_id FROM sleep_schedules WHERE enabled = 1
			UNION ALL
			SELECT 'auto_promote', app_name, app_name, target_app, enabled_by_type, enabled_by_id FROM app_auto_promote WHERE enabled = 1
			UNION ALL
			SELECT 'app_expiry', app_name, app_name, app_name, setter_type, setter_id FROM app_expiry WHERE stopped_at = ''
		)
		SELECT kind, id, name, target, CASE WHEN ptype = ? THEN pid ELSE '' END FROM held
		WHERE pid != '' AND ((ptype = ? AND pid = ?) OR (ptype = ? AND pid IN (SELECT value FROM json_each(?))))
		ORDER BY kind, target, name, id`,
		PrincipalTypeToken, PrincipalTypeUser, userID, PrincipalTypeToken, string(ids))
}

// ListOffboardingLeftovers returns shared records that keep working after userID is gone.
// Git connections store only the creator's display name, so they are matched by it.
func (db *DB) ListOffboardingLeftovers(ctx context.Context, userID, displayName string, tokenIDs []string) ([]OffboardingRow, error) {
	ids, err := json.Marshal(nonNilSlice(tokenIDs))
	if err != nil {
		return nil, fmt.Errorf("store: offboarding leftovers: marshal ids: %w", err)
	}
	return db.offboardingRows(ctx, "leftovers", `
		SELECT 'git_connection' AS kind, id, label AS name, host AS target, '' FROM git_provider_connections WHERE created_by != '' AND created_by = ?
		UNION ALL
		SELECT 'ssh_key', id, name, '', '' FROM account_ssh_keys WHERE created_by != '' AND (created_by = ? OR created_by IN (SELECT value FROM json_each(?)))
		UNION ALL
		SELECT 'oncall_schedule', id, name, app, '' FROM oncall_schedules
		WHERE id IN (SELECT schedule_id FROM oncall_members WHERE user_id = ? UNION SELECT schedule_id FROM oncall_overrides WHERE user_id = ?)
		ORDER BY kind, name, id`,
		displayName, userID, string(ids), userID, userID)
}

// ListOffboardingInvites returns unused, unexpired invites and join tokens userID issued. They
// outlive their creator, so anyone holding one could still get in.
func (db *DB) ListOffboardingInvites(ctx context.Context, userID string, now time.Time) ([]OffboardingRow, error) {
	at := formatTime(now)
	return db.offboardingRows(ctx, "invites", `
		SELECT 'instance_invite' AS kind, id, email AS name, '' AS target, '' FROM invites
		WHERE created_by = ? AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > ?
		UNION ALL
		SELECT 'team_invite', id, email, team_id, '' FROM team_invites
		WHERE created_by = ? AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > ?
		UNION ALL
		SELECT 'node_join', id, '', '', '' FROM node_join_tokens
		WHERE owner_id = ? AND used_at IS NULL AND expires_at > ?
		ORDER BY kind, name, id`,
		userID, at, userID, at, userID, at)
}

// ListOffboardingSAML returns enabled SAML connections that would create userID again at the next sign-in.
func (db *DB) ListOffboardingSAML(ctx context.Context, userID string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT DISTINCT c.name FROM sso_saml_connections c
		JOIN theauth_saml_identities i ON i.connection_id = c.library_id
		JOIN authengine_user_map m ON m.engine_id = i.user_id
		WHERE m.legacy_id = ? AND c.enabled = 1 AND c.jit_provisioning = 1 ORDER BY c.name`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: offboarding saml: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: scan offboarding saml: %w", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: offboarding saml: %w", err)
	}
	return out, nil
}

// OffboardingDirectoryAccount reports whether a directory created or switched off userID. Membership alone does not
// tell: a directory that deactivates a person also drops their membership.
func (db *DB) OffboardingDirectoryAccount(ctx context.Context, userID, deactivatedAction, deactivatedPath string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM theauth_users u JOIN authengine_user_map m ON m.engine_id = u.id WHERE m.legacy_id = ? AND u.external_id != '')
			+ (SELECT COUNT(*) FROM audit_log WHERE action = ? AND path = ?)`,
		userID, deactivatedAction, deactivatedPath).Scan(&n); err != nil {
		return false, fmt.Errorf("store: directory account %q: %w", userID, err)
	}
	return n > 0, nil
}

func (db *DB) offboardingRows(ctx context.Context, what, query string, args ...any) ([]OffboardingRow, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: offboarding %s: %w", what, err)
	}
	defer func() { _ = rows.Close() }()
	out := []OffboardingRow{}
	for rows.Next() {
		var r OffboardingRow
		if err := rows.Scan(&r.Kind, &r.ID, &r.Name, &r.Target, &r.ViaToken); err != nil {
			return nil, fmt.Errorf("store: scan offboarding %s: %w", what, err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: offboarding %s: %w", what, err)
	}
	return out, nil
}
