package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// RetentionTable names a history table the cleanup center bounds by age.
type RetentionTable string

// Tables bounded by RetentionDeleteOlder.
const (
	RetentionAuthSessions    RetentionTable = "theauth_sessions"
	RetentionAuthDeviceCodes RetentionTable = "theauth_device_codes"
	RetentionAuthMagicLinks  RetentionTable = "theauth_magic_links"
	RetentionAIChatMessages  RetentionTable = "ai_chat_messages"
	RetentionAIChatSessions  RetentionTable = "ai_chat_sessions"
	RetentionAIUsage         RetentionTable = "ai_usage"
	RetentionRestoreHistory  RetentionTable = "restore_history"
	RetentionPITRRestore     RetentionTable = "pitr_restore_history"
	RetentionFailedBackups   RetentionTable = "backup_history"
	RetentionFailedStackRuns RetentionTable = "compose_service_backup_runs"
	RetentionBackupDrills    RetentionTable = "backup_drills"
	RetentionProbeAttempts   RetentionTable = "probe_attempts"
	RetentionAppEvents       RetentionTable = "app_events"
	RetentionForgeStatus     RetentionTable = "forge_status_reports"
	RetentionAppSchedule     RetentionTable = "app_schedule_history"
	RetentionCanaryOutcomes  RetentionTable = "canary_outcomes"
	RetentionUsageCostDaily  RetentionTable = "usage_cost_daily"
	RetentionStatusIncidents RetentionTable = "status_incidents"
	RetentionDeployAttempts  RetentionTable = "deploy_attempts"
	RetentionNodeStatus      RetentionTable = "node_status_events"
	RetentionNodeSecurity    RetentionTable = "node_security_events"
	RetentionSpendEvents     RetentionTable = "spend_budget_events"

	RetentionMCPOAuthRequests RetentionTable = "mcp_oauth_requests"
	RetentionMCPOAuthRefresh  RetentionTable = "mcp_oauth_refresh"
	RetentionMCPOAuthTokens   RetentionTable = "mcp_oauth_tokens" //nolint:gosec // table name, not a credential
	RetentionMCPOAuthGrants   RetentionTable = "mcp_oauth_grants"
)

const (
	usageCostDayLayout        = "2006-01-02"
	goTimeStringLayout        = "2006-01-02 15:04:05.999999999 -0700 MST"
	retentionDefaultBatchSize = 1000
)

// retentionSpec holds whole statements per table so no SQL is assembled from pieces. Each count and delete
// takes one bound cutoff and removes only rows that are finished and strictly older than it.
type retentionSpec struct {
	stats, countOlder, deleteOlder string
	arg                            func(time.Time) any
	// beforeDelete settles what depends on the rows deleteOlder is about to remove; it takes the same cutoff.
	beforeDelete string
	// capCount and capDelete bound rows per app by count, for rows not older than the cutoff; they take (cutoff, max[, limit]).
	capCount, capDelete string
	parse               func(string) (time.Time, error)
	// attempts marks deploy attempts: deleteOlder and capDelete select ids, removed with their dependents.
	attempts bool
}

func argMicro(t time.Time) any { return t.UTC().UnixMicro() }

func parseMicro(s string) (time.Time, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: parse unix micro %q: %w", s, err)
	}
	return time.UnixMicro(n).UTC(), nil
}

func argUnix(t time.Time) any { return t.UTC().Unix() }

func parseUnix(s string) (time.Time, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: parse unix seconds %q: %w", s, err)
	}
	return time.Unix(n, 0).UTC(), nil
}

func argTime(t time.Time) any { return t.UTC() }

// parseDriverTime reads a time.Time the sqlite driver stored as text.
func parseDriverTime(s string) (time.Time, error) {
	if i := strings.Index(s, " m="); i >= 0 {
		s = s[:i]
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	t, err := time.Parse(goTimeStringLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: parse stored time %q: %w", s, err)
	}
	return t.UTC(), nil
}

func argUnixMilli(t time.Time) any { return t.UTC().UnixMilli() }

func parseUnixMilli(s string) (time.Time, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: parse unix millis %q: %w", s, err)
	}
	return time.UnixMilli(n).UTC(), nil
}

func argRFC3339(t time.Time) any { return t.UTC().Format(time.RFC3339) }

func argRFC3339Nano(t time.Time) any { return t.UTC().Format(time.RFC3339Nano) }

func argEventTime(t time.Time) any { return t.UTC().Format(appEventTimeFormat) }

func argDay(t time.Time) any { return t.UTC().Format(usageCostDayLayout) }

func parseDay(s string) (time.Time, error) { return time.Parse(usageCostDayLayout, s) }

// restoreHistoryOld keeps every restore of a volume with a cut off one that waits: together they tell where its files are.
const restoreHistoryOld = `status != 'running' AND started_at < ? AND NOT EXISTS (SELECT 1 FROM restore_history w JOIN desired_services s ON s.name = w.service_name
	WHERE w.service_name = restore_history.service_name AND w.volume_name = restore_history.volume_name AND restore_history.resource_kind = 'volume' AND ` + waitingRestoreRow + `)`

// pitrRestoreOld keeps the rows that tell a later restore which log branch to follow: the ones that are not settled,
// the rolled back ones while their database has a base backup, and the ones that took while it has one from before them.
const pitrRestoreOld = `status <> 'running' AND started_at < ? AND held_volume = '' AND fork_state <> '` + PITRForkOpen + `'
	AND NOT (fork_state = '` + PITRForkUndone + `' AND EXISTS (SELECT 1 FROM base_backup_history b
		WHERE b.database_name = pitr_restore_history.database_name AND b.status = 'succeeded'))
	AND NOT ((status = 'succeeded' OR fork_state = '` + PITRForkKept + `') AND instr(error, '` + PITRCloneNotePrefix + `') <> 1
		AND EXISTS (SELECT 1 FROM base_backup_history b WHERE b.database_name = pitr_restore_history.database_name AND b.status = 'succeeded'
			AND b.started_at <= COALESCE(NULLIF(pitr_restore_history.forked_at, ''), pitr_restore_history.finished_at)))`

// appEventsOverCap selects the events ranked beyond the newest ?2 of their app.
const appEventsOverCap = `SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY app_name ORDER BY created_at DESC, id DESC) AS rn FROM app_events) WHERE rn > ?2`

// deployAttemptKept lists the attempts a prune never removes: unfinished ones, pinned ones and the newest succeeded
// deploy of each service, which is what the app currently runs and rolls back to.
const deployAttemptKept = `status NOT IN ('succeeded', 'failed', 'superseded', 'canceled', 'refused')
	OR id IN (SELECT deploy_attempt_id FROM deploy_pins)
	OR id IN (SELECT deploy_attempt_id FROM rollback_pins)
	OR id IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY service_name ORDER BY started_at DESC, id DESC) AS rn
		FROM deploy_attempts WHERE status = 'succeeded') WHERE rn = 1)`

const deployAttemptsOverCap = `SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY service_name ORDER BY started_at DESC, id DESC) AS rn
	FROM deploy_attempts WHERE NOT (` + deployAttemptKept + `)) WHERE rn > ?2`

// failedBackupOld selects failed attempts that may expire. The newest failure of each resource stays so alerts and
// the history still show it, and so does any row another record points at. Succeeded rows are never matched.
// A canceled run is not a failure: it expires by age and never takes the newest failure's place.
const failedBackupOld = `status = 'failed' AND started_at < ?
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY resource_kind, database_name, service_name, volume_name
		ORDER BY started_at DESC, id DESC) AS rn FROM backup_history WHERE status = 'failed' AND canceled_at = '') WHERE rn = 1)
	AND id NOT IN (SELECT history_id FROM backup_pins)
	AND id NOT IN (SELECT backup_history_id FROM restore_history)
	AND id NOT IN (SELECT backup_history_id FROM backup_verification)
	AND id NOT IN (SELECT backup_history_id FROM clone_restores)
	AND id NOT IN (SELECT backup_history_id FROM volume_clone_restores)
	AND id NOT IN (SELECT backup_history_id FROM project_restore_point_items)
	AND id NOT IN (SELECT backup_history_id FROM deploy_db_snapshots)
	AND id NOT IN (SELECT backup_id FROM db_upgrade_runs)`

const failedStackRunOld = `status = 'failed' AND started_at < ?
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY app, service ORDER BY started_at DESC, id DESC) AS rn
		FROM compose_service_backup_runs WHERE status = 'failed') WHERE rn = 1)`

var retentionTables = map[RetentionTable]retentionSpec{
	RetentionAuthSessions: {
		arg: argMicro, parse: parseMicro,
		stats:       `SELECT COUNT(*), COALESCE(CAST(MIN(expires_at) AS TEXT), '') FROM theauth_sessions`,
		countOlder:  `SELECT COUNT(*) FROM theauth_sessions WHERE expires_at < ?`,
		deleteOlder: `DELETE FROM theauth_sessions WHERE rowid IN (SELECT rowid FROM theauth_sessions WHERE expires_at < ? LIMIT ?)`,
	},
	RetentionAuthDeviceCodes: {
		arg: argMicro, parse: parseMicro,
		stats:       `SELECT COUNT(*), COALESCE(CAST(MIN(expires_at) AS TEXT), '') FROM theauth_device_codes`,
		countOlder:  `SELECT COUNT(*) FROM theauth_device_codes WHERE expires_at < ?`,
		deleteOlder: `DELETE FROM theauth_device_codes WHERE rowid IN (SELECT rowid FROM theauth_device_codes WHERE expires_at < ? LIMIT ?)`,
	},
	RetentionAuthMagicLinks: {
		arg: argMicro, parse: parseMicro,
		stats:       `SELECT COUNT(*), COALESCE(CAST(MIN(expires_at) AS TEXT), '') FROM theauth_magic_links`,
		countOlder:  `SELECT COUNT(*) FROM theauth_magic_links WHERE expires_at < ?`,
		deleteOlder: `DELETE FROM theauth_magic_links WHERE rowid IN (SELECT rowid FROM theauth_magic_links WHERE expires_at < ? LIMIT ?)`,
	},
	// A message goes only when its whole chat has been idle past the cutoff, so a chat that continues keeps a replayable history.
	RetentionAIChatMessages: {
		arg: argTime, parse: parseDriverTime,
		stats:      `SELECT COUNT(*), COALESCE(CAST(MIN(created_at) AS TEXT), '') FROM ai_chat_messages`,
		countOlder: `SELECT COUNT(*) FROM ai_chat_messages WHERE session_id IN (SELECT id FROM ai_chat_sessions WHERE updated_at < ?)`,
		deleteOlder: `DELETE FROM ai_chat_messages WHERE rowid IN (SELECT rowid FROM ai_chat_messages
			WHERE session_id IN (SELECT id FROM ai_chat_sessions WHERE updated_at < ?) LIMIT ?)`,
	},
	RetentionAIChatSessions: {
		arg: argTime, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(CAST(MIN(updated_at) AS TEXT), '') FROM ai_chat_sessions`,
		countOlder:  `SELECT COUNT(*) FROM ai_chat_sessions WHERE updated_at < ?`,
		deleteOlder: `DELETE FROM ai_chat_sessions WHERE rowid IN (SELECT rowid FROM ai_chat_sessions WHERE updated_at < ? LIMIT ?)`,
	},
	RetentionAIUsage: {
		arg: argRFC3339, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(created_at), '') FROM ai_usage`,
		countOlder:  `SELECT COUNT(*) FROM ai_usage WHERE created_at < ?`,
		deleteOlder: `DELETE FROM ai_usage WHERE id IN (SELECT id FROM ai_usage WHERE created_at < ? LIMIT ?)`,
	},
	RetentionRestoreHistory: {
		arg: argRFC3339, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(started_at), '') FROM restore_history`,
		countOlder:  `SELECT COUNT(*) FROM restore_history WHERE ` + restoreHistoryOld,
		deleteOlder: `DELETE FROM restore_history WHERE id IN (SELECT id FROM restore_history WHERE ` + restoreHistoryOld + ` LIMIT ?)`,
	},
	RetentionPITRRestore: {
		arg: argRFC3339, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(started_at), '') FROM pitr_restore_history`,
		countOlder:  `SELECT COUNT(*) FROM pitr_restore_history WHERE ` + pitrRestoreOld,
		deleteOlder: `DELETE FROM pitr_restore_history WHERE id IN (SELECT id FROM pitr_restore_history WHERE ` + pitrRestoreOld + ` LIMIT ?)`,
	},
	RetentionFailedBackups: {
		arg: argRFC3339, parse: parseDriverTime,
		stats:      `SELECT COUNT(*), COALESCE(MIN(started_at), '') FROM backup_history WHERE status = 'failed'`,
		countOlder: `SELECT COUNT(*) FROM backup_history WHERE ` + failedBackupOld,
		// The row is the only record of a partial upload, so its object is queued for deletion first.
		beforeDelete: `INSERT INTO backup_object_tombstones (target_id, object_key, reason, created_at)
			SELECT target_id, object_key, 'failed backup expired', strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM backup_history
			WHERE ` + failedBackupOld + ` AND object_key != '' AND target_id IN (SELECT id FROM backup_targets)
			AND NOT EXISTS (SELECT 1 FROM backup_history o WHERE o.target_id = backup_history.target_id AND o.object_key = backup_history.object_key AND o.status != 'failed')
			ON CONFLICT(target_id, object_key) DO NOTHING`,
		deleteOlder: `DELETE FROM backup_history WHERE id IN (SELECT id FROM backup_history WHERE ` + failedBackupOld + ` LIMIT ?)`,
	},
	RetentionFailedStackRuns: {
		arg: argRFC3339, parse: parseDriverTime,
		stats:      `SELECT COUNT(*), COALESCE(MIN(started_at), '') FROM compose_service_backup_runs WHERE status = 'failed'`,
		countOlder: `SELECT COUNT(*) FROM compose_service_backup_runs WHERE ` + failedStackRunOld,
		// The row is the only record of a partial upload, so its object is queued for deletion first.
		beforeDelete: `INSERT INTO backup_object_tombstones (target_id, object_key, reason, created_at)
			SELECT target_id, object_key, 'failed backup expired', strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM compose_service_backup_runs
			WHERE ` + failedStackRunOld + ` AND object_key != '' AND target_id IN (SELECT id FROM backup_targets)
			AND NOT EXISTS (SELECT 1 FROM compose_service_backup_runs o WHERE o.target_id = compose_service_backup_runs.target_id AND o.object_key = compose_service_backup_runs.object_key AND o.status != 'failed')
			ON CONFLICT(target_id, object_key) DO NOTHING`,
		deleteOlder: `DELETE FROM compose_service_backup_runs WHERE id IN (SELECT id FROM compose_service_backup_runs WHERE ` + failedStackRunOld + ` LIMIT ?)`,
	},
	RetentionBackupDrills: {
		arg: argRFC3339, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(started_at), '') FROM backup_drills`,
		countOlder:  `SELECT COUNT(*) FROM backup_drills WHERE status != 'running' AND started_at < ?`,
		deleteOlder: `DELETE FROM backup_drills WHERE id IN (SELECT id FROM backup_drills WHERE status != 'running' AND started_at < ? LIMIT ?)`,
	},
	RetentionProbeAttempts: {
		arg: argRFC3339Nano, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(probed_at), '') FROM probe_attempts`,
		countOlder:  `SELECT COUNT(*) FROM probe_attempts WHERE probed_at < ?`,
		deleteOlder: `DELETE FROM probe_attempts WHERE id IN (SELECT id FROM probe_attempts WHERE probed_at < ? LIMIT ?)`,
	},
	RetentionAppEvents: {
		arg: argEventTime, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(created_at), '') FROM app_events`,
		countOlder:  `SELECT COUNT(*) FROM app_events WHERE created_at < ?`,
		deleteOlder: `DELETE FROM app_events WHERE id IN (SELECT id FROM app_events WHERE created_at < ? LIMIT ?)`,
		capCount:    `SELECT COUNT(*) FROM app_events WHERE created_at >= ?1 AND id IN (` + appEventsOverCap + `)`,
		capDelete:   `DELETE FROM app_events WHERE id IN (SELECT id FROM app_events WHERE created_at >= ?1 AND id IN (` + appEventsOverCap + `) LIMIT ?3)`,
	},
	RetentionForgeStatus: {
		arg: argEventTime, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(created_at), '') FROM forge_status_reports`,
		countOlder:  `SELECT COUNT(*) FROM forge_status_reports WHERE created_at < ?`,
		deleteOlder: `DELETE FROM forge_status_reports WHERE id IN (SELECT id FROM forge_status_reports WHERE created_at < ? LIMIT ?)`,
	},
	RetentionAppSchedule: {
		arg: argRFC3339Nano, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(created_at), '') FROM app_schedule_history`,
		countOlder:  `SELECT COUNT(*) FROM app_schedule_history WHERE created_at < ?`,
		deleteOlder: `DELETE FROM app_schedule_history WHERE id IN (SELECT id FROM app_schedule_history WHERE created_at < ? LIMIT ?)`,
	},
	RetentionCanaryOutcomes: {
		arg: argRFC3339, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(at), '') FROM canary_outcomes`,
		countOlder:  `SELECT COUNT(*) FROM canary_outcomes WHERE at < ?`,
		deleteOlder: `DELETE FROM canary_outcomes WHERE service_name IN (SELECT service_name FROM canary_outcomes WHERE at < ? LIMIT ?)`,
	},
	// A snapshot day is removed only when the whole day lies before the cutoff.
	RetentionUsageCostDaily: {
		arg: argDay, parse: parseDay,
		stats:       `SELECT COUNT(*), COALESCE(MIN(day), '') FROM usage_cost_daily`,
		countOlder:  `SELECT COUNT(*) FROM usage_cost_daily WHERE day < ?`,
		deleteOlder: `DELETE FROM usage_cost_daily WHERE rowid IN (SELECT rowid FROM usage_cost_daily WHERE day < ? LIMIT ?)`,
	},
	RetentionMCPOAuthRequests: {
		arg: argUnix, parse: parseUnix,
		stats:       `SELECT COUNT(*), COALESCE(CAST(MIN(expires_at) AS TEXT), '') FROM mcp_oauth_requests`,
		countOlder:  `SELECT COUNT(*) FROM mcp_oauth_requests WHERE expires_at < ?`,
		deleteOlder: `DELETE FROM mcp_oauth_requests WHERE rowid IN (SELECT rowid FROM mcp_oauth_requests WHERE expires_at < ? LIMIT ?)`,
	},
	// A used refresh row is kept for the window so a replay still reaches reuse detection.
	RetentionMCPOAuthRefresh: {
		arg: argUnix, parse: parseUnix,
		stats:       `SELECT COUNT(*), COALESCE(CAST(MIN(expires_at) AS TEXT), '') FROM mcp_oauth_refresh`,
		countOlder:  `SELECT COUNT(*) FROM mcp_oauth_refresh WHERE expires_at < ?1 OR used_at < ?1`,
		deleteOlder: `DELETE FROM mcp_oauth_refresh WHERE rowid IN (SELECT rowid FROM mcp_oauth_refresh WHERE expires_at < ?1 OR used_at < ?1 LIMIT ?2)`,
	},
	// Token rows go before their grant; a dead grant is revoked or past its hard expiry.
	RetentionMCPOAuthTokens: {
		arg: argUnix, parse: parseUnix,
		stats:       `SELECT COUNT(*), COALESCE(CAST(MIN(created_at) AS TEXT), '') FROM mcp_oauth_tokens`,
		countOlder:  `SELECT COUNT(*) FROM mcp_oauth_tokens WHERE grant_id IN (SELECT id FROM mcp_oauth_grants WHERE revoked_at < ?1 OR expires_at < ?1)`,
		deleteOlder: `DELETE FROM mcp_oauth_tokens WHERE rowid IN (SELECT rowid FROM mcp_oauth_tokens WHERE grant_id IN (SELECT id FROM mcp_oauth_grants WHERE revoked_at < ?1 OR expires_at < ?1) LIMIT ?2)`,
	},
	RetentionMCPOAuthGrants: {
		arg: argUnix, parse: parseUnix,
		stats:       `SELECT COUNT(*), COALESCE(CAST(MIN(created_at) AS TEXT), '') FROM mcp_oauth_grants`,
		countOlder:  `SELECT COUNT(*) FROM mcp_oauth_grants WHERE revoked_at < ?1 OR expires_at < ?1`,
		deleteOlder: `DELETE FROM mcp_oauth_grants WHERE rowid IN (SELECT rowid FROM mcp_oauth_grants WHERE revoked_at < ?1 OR expires_at < ?1 LIMIT ?2)`,
	},
	RetentionDeployAttempts: {
		arg: argRFC3339Nano, parse: parseDriverTime, attempts: true,
		stats:       `SELECT COUNT(*), COALESCE(MIN(started_at), '') FROM deploy_attempts`,
		countOlder:  `SELECT COUNT(*) FROM deploy_attempts WHERE started_at < ? AND NOT (` + deployAttemptKept + `)`,
		deleteOlder: `SELECT id FROM deploy_attempts WHERE started_at < ? AND NOT (` + deployAttemptKept + `) LIMIT ?`,
		capCount:    `SELECT COUNT(*) FROM deploy_attempts WHERE started_at >= ?1 AND id IN (` + deployAttemptsOverCap + `)`,
		capDelete:   `SELECT id FROM deploy_attempts WHERE started_at >= ?1 AND id IN (` + deployAttemptsOverCap + `) LIMIT ?3`,
	},
	RetentionNodeStatus: {
		arg: argRFC3339Nano, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(created_at), '') FROM node_status_events`,
		countOlder:  `SELECT COUNT(*) FROM node_status_events WHERE created_at < ?`,
		deleteOlder: `DELETE FROM node_status_events WHERE id IN (SELECT id FROM node_status_events WHERE created_at < ? LIMIT ?)`,
	},
	RetentionNodeSecurity: {
		arg: argUnixMilli, parse: parseUnixMilli,
		stats:       `SELECT COUNT(*), COALESCE(CAST(MIN(last_at) AS TEXT), '') FROM node_security_events`,
		countOlder:  `SELECT COUNT(*) FROM node_security_events WHERE last_at < ?`,
		deleteOlder: `DELETE FROM node_security_events WHERE id IN (SELECT id FROM node_security_events WHERE last_at < ? LIMIT ?)`,
	},
	RetentionSpendEvents: {
		arg: argRFC3339Nano, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(MIN(created_at), '') FROM spend_budget_events`,
		countOlder:  `SELECT COUNT(*) FROM spend_budget_events WHERE created_at < ?`,
		deleteOlder: `DELETE FROM spend_budget_events WHERE id IN (SELECT id FROM spend_budget_events WHERE created_at < ? LIMIT ?)`,
	},
	RetentionStatusIncidents: {
		arg: argRFC3339Nano, parse: parseDriverTime,
		stats: `SELECT COUNT(*), COALESCE(MIN(updated_at), '') FROM status_incidents`,
		countOlder: `SELECT COUNT(*) FROM status_incidents WHERE (status IN ('resolved', 'completed') OR (published = 0 AND internal_state = 'resolved')) AND updated_at < ?
			AND id NOT IN (SELECT incident_id FROM incident_postmortems WHERE state = 'published')`,
		deleteOlder: `DELETE FROM status_incidents WHERE id IN (SELECT id FROM status_incidents WHERE (status IN ('resolved', 'completed') OR (published = 0 AND internal_state = 'resolved')) AND updated_at < ?
			AND id NOT IN (SELECT incident_id FROM incident_postmortems WHERE state = 'published') LIMIT ?)`,
	},
}

// RetentionStats measures t: row count, oldest row time and on-disk size.
func (db *DB) RetentionStats(ctx context.Context, t RetentionTable) (CleanupTableStats, error) {
	spec, ok := retentionTables[t]
	if !ok {
		return CleanupTableStats{}, fmt.Errorf("store: %q is not a retention table", t)
	}
	var st CleanupTableStats
	var oldest string
	if err := db.QueryRowContext(ctx, spec.stats).Scan(&st.Rows, &oldest); err != nil {
		return st, fmt.Errorf("store: measure %s: %w", t, err)
	}
	if oldest != "" {
		st.Oldest, _ = spec.parse(oldest)
	}
	st.Bytes = db.tableBytes(ctx, string(t))
	return st, nil
}

// RetentionCountOlder counts the rows RetentionDeleteOlder would remove for the same cutoff.
func (db *DB) RetentionCountOlder(ctx context.Context, t RetentionTable, cutoff time.Time) (int64, error) {
	spec, ok := retentionTables[t]
	if !ok {
		return 0, fmt.Errorf("store: %q is not a retention table", t)
	}
	var n int64
	if err := db.QueryRowContext(ctx, spec.countOlder, spec.arg(cutoff)).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count old %s: %w", t, err)
	}
	return n, nil
}

// RetentionDeleteOlder removes finished rows of t strictly older than cutoff, batch rows per statement, and
// returns how many it removed. It stops between batches when ctx ends.
func (db *DB) RetentionDeleteOlder(ctx context.Context, t RetentionTable, cutoff time.Time, batch int) (int64, error) {
	spec, ok := retentionTables[t]
	if !ok {
		return 0, fmt.Errorf("store: %q is not a retention table", t)
	}
	if batch <= 0 {
		batch = retentionDefaultBatchSize
	}
	if spec.attempts {
		batch = min(batch, attemptPurgeChunk)
		if err := db.sweepOrphanAttemptRows(ctx, spec.arg(cutoff)); err != nil {
			return 0, fmt.Errorf("store: purge %s orphans: %w", t, err)
		}
	}
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, fmt.Errorf("store: purge %s: %w", t, err)
		}
		if spec.beforeDelete != "" {
			if _, err := db.ExecContext(ctx, spec.beforeDelete, spec.arg(cutoff)); err != nil {
				return total, fmt.Errorf("store: purge %s dependents: %w", t, err)
			}
		}
		n, err := db.retentionDelete(ctx, spec, spec.deleteOlder, spec.arg(cutoff), batch)
		if err != nil {
			return total, fmt.Errorf("store: purge %s: %w", t, err)
		}
		total += n
		if n < int64(batch) {
			return total, nil
		}
	}
}

// RetentionCountOverCap counts the rows beyond the newest keep per app that are not older than cutoff
// (older ones are RetentionCountOlder's). A table without a row cap, or keep <= 0, counts 0.
func (db *DB) RetentionCountOverCap(ctx context.Context, t RetentionTable, cutoff time.Time, keep int) (int64, error) {
	spec, ok := retentionTables[t]
	if !ok || spec.capCount == "" || keep <= 0 {
		return 0, nil
	}
	var n int64
	if err := db.QueryRowContext(ctx, spec.capCount, spec.arg(cutoff), keep).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count over cap %s: %w", t, err)
	}
	return n, nil
}

// RetentionDeleteOverCap removes the rows RetentionCountOverCap counts, in batches. Run it after the age
// pass so the newest keep rows per app are what is left.
func (db *DB) RetentionDeleteOverCap(ctx context.Context, t RetentionTable, cutoff time.Time, keep, batch int) (int64, error) {
	spec, ok := retentionTables[t]
	if !ok || spec.capDelete == "" || keep <= 0 {
		return 0, nil
	}
	if batch <= 0 {
		batch = retentionDefaultBatchSize
	}
	if spec.attempts {
		batch = min(batch, attemptPurgeChunk)
	}
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, fmt.Errorf("store: cap %s: %w", t, err)
		}
		n, err := db.retentionDelete(ctx, spec, spec.capDelete, spec.arg(cutoff), keep, batch)
		if err != nil {
			return total, fmt.Errorf("store: cap %s: %w", t, err)
		}
		total += n
		if n < int64(batch) {
			return total, nil
		}
	}
}

// attemptPurgeChunk keeps one id list under the SQL variable limit.
const attemptPurgeChunk = 500

// retentionDelete runs one batch and returns how many rows of the table itself it removed. For deploy
// attempts the ids are picked and removed with their dependents in one transaction.
func (db *DB) retentionDelete(ctx context.Context, spec retentionSpec, query string, args ...any) (int64, error) {
	if !spec.attempts {
		res, err := db.ExecContext(ctx, query, args...)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return n, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	if err := deleteAttemptRows(ctx, tx, ids, deployURLsTable); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int64(len(ids)), nil
}

// sweepOrphanAttemptRows removes rows older than cutoff whose attempt row is already gone.
func (db *DB) sweepOrphanAttemptRows(ctx context.Context, cutoff any) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, d := range attemptDependents {
		if d.orphan == "" {
			continue
		}
		q := "DELETE FROM " + d.table + " WHERE " + d.column + " != '' AND " + d.orphan + //nolint:gosec // every part comes from the fixed list
			" AND " + d.column + " NOT IN (SELECT id FROM deploy_attempts)"
		if _, err := tx.ExecContext(ctx, q, cutoff); err != nil {
			return fmt.Errorf("sweep %s: %w", d.table, err)
		}
	}
	return tx.Commit()
}
