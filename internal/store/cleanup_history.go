package store

import (
	"context"
	"fmt"
	"time"
)

// History tables no rule covered before. Build records, attestations and approvals are
// deliberately absent: images still in use and audits point at them.
const (
	RetentionFailedCalls      RetentionTable = "function_invocations"
	RetentionBuildQueueEvents RetentionTable = "build_queue_events"
	RetentionLogArchiveRuns   RetentionTable = "log_archive_runs"
	RetentionHubSyncRuns      RetentionTable = "hub_sync_runs"
	RetentionDomainRuns       RetentionTable = "domain_automation_runs"
	RetentionForgeDeployments RetentionTable = "forge_deployments"
	RetentionFixitAttempts    RetentionTable = "fixit_attempts"
	RetentionDeploySummaries  RetentionTable = "deploy_ai_summaries"
	RetentionLoginLinks       RetentionTable = "login_links"
	RetentionSessionLinks     RetentionTable = "session_link_tokens" //nolint:gosec // table name, not a credential
	RetentionSessionActivity  RetentionTable = "session_activity"
	RetentionRehydrateRuns    RetentionTable = "rehydrate_runs"
	RetentionTeamEvents       RetentionTable = "team_events"
	RetentionSilences         RetentionTable = "silences"
)

// fixitAttemptsKept covers the attempts the fix engine reads back for backoff and loop guards.
const fixitAttemptsKept = "5"

// The newest dead call of each function stays, so its page still shows the last failure.
const failedCallOld = `status = 'dead' AND updated_at < ?1
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY function ORDER BY updated_at DESC, id DESC) AS rn
		FROM function_invocations WHERE status = 'dead') WHERE rn = 1)`

const buildQueueEventOld = `created_at < ?1 AND id < (SELECT MAX(id) FROM build_queue_events)`

const logArchiveRunOld = `status != 'running' AND started_at < ?1
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY app_name, policy_id, target_id, kind ORDER BY started_at DESC, id DESC) AS rn
		FROM log_archive_runs) WHERE rn = 1)
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY app_name, policy_id, target_id, kind ORDER BY started_at DESC, id DESC) AS rn
		FROM log_archive_runs WHERE status = 'succeeded') WHERE rn = 1)`

// Both the newest run and the newest good run of each kind are read by the sync status.
const hubSyncRunOld = `status != 'running' AND started_at < ?1
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY org_id, provider, kind ORDER BY started_at DESC, id DESC) AS rn
		FROM hub_sync_runs) WHERE rn = 1)
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY org_id, provider, kind ORDER BY finished_at DESC, id DESC) AS rn
		FROM hub_sync_runs WHERE status IN ('success', 'partial')) WHERE rn = 1)`

// The newest run of a domain, and its newest one not yet undone, keep their undo steps.
const domainRunOld = `created_at < ?1
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY domain ORDER BY created_at DESC, id DESC) AS rn
		FROM domain_automation_runs) WHERE rn = 1)
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY domain ORDER BY created_at DESC, id DESC) AS rn
		FROM domain_automation_runs WHERE undone_at IS NULL) WHERE rn = 1)`

// Only closed states go: live and in-progress rows are still updated on the forge.
const forgeDeploymentOld = `state IN ('failure', 'inactive') AND created_at < ?1
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY app_name, environment ORDER BY created_at DESC, id DESC) AS rn
		FROM forge_deployments) WHERE rn = 1)`

const fixitAttemptOld = `at < ?1
	AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY fix_id, subject ORDER BY id DESC) AS rn
		FROM fixit_attempts) WHERE rn <= ` + fixitAttemptsKept + `)`

// A summary goes only once its deploy is gone, so no page loses one or pays for it again.
const deploySummaryOld = `created_at < ?1 AND deploy_id NOT IN (SELECT id FROM deploy_attempts)`

// A link that made a session stays while the session exists: it marks that session as a link sign-in.
const loginLinkOld = `(used_at < ?1 OR revoked_at < ?1 OR expires_at < ?1)
	AND (session_id = '' OR session_id NOT IN (SELECT id FROM theauth_sessions))`

const sessionLinkOld = `(used_at < ?1 OR expires_at < ?1)`

const sessionActivityOld = `last_seen_at < ?1 AND session_id NOT IN (SELECT id FROM theauth_sessions)`

// Unfinished recovery runs stay, and so does the newest run: the recovery page and a resume read it.
const rehydrateRunOld = `finished_at != '' AND started_at < ?1
	AND id NOT IN (SELECT id FROM rehydrate_runs ORDER BY started_at DESC, id DESC LIMIT 1)`

const teamEventOld = `created_at < ?1`

// Only a silence that ended goes: one with no end, or still in force, is never old.
const silenceOld = `until IS NOT NULL AND until != '' AND until < ?1`

func historySpec(table RetentionTable, column, statsWhere, old string) retentionSpec {
	// ref: 7d5eea5dfe5b
	t := string(table)
	return retentionSpec{
		arg: argRFC3339Nano, parse: parseDriverTime,
		stats:       `SELECT COUNT(*), COALESCE(CAST(MIN(` + column + `) AS TEXT), '') FROM ` + t + statsWhere,
		countOlder:  `SELECT COUNT(*) FROM ` + t + ` WHERE ` + old,
		deleteOlder: `DELETE FROM ` + t + ` WHERE rowid IN (SELECT rowid FROM ` + t + ` WHERE ` + old + ` LIMIT ?2)`,
	}
}

func init() {
	activity := historySpec(RetentionSessionActivity, "last_seen_at", "", sessionActivityOld)
	activity.arg, activity.parse = argUnix, parseUnix
	rehydrate := historySpec(RetentionRehydrateRuns, "started_at", "", rehydrateRunOld)
	rehydrate.arg = argRFC3339
	silences := historySpec(RetentionSilences, "created_at", "", silenceOld)
	silences.arg = argRFC3339
	for t, spec := range map[RetentionTable]retentionSpec{
		RetentionFailedCalls:      historySpec(RetentionFailedCalls, "updated_at", ` WHERE status = 'dead'`, failedCallOld),
		RetentionBuildQueueEvents: historySpec(RetentionBuildQueueEvents, "created_at", "", buildQueueEventOld),
		RetentionLogArchiveRuns:   historySpec(RetentionLogArchiveRuns, "started_at", "", logArchiveRunOld),
		RetentionHubSyncRuns:      historySpec(RetentionHubSyncRuns, "started_at", "", hubSyncRunOld),
		RetentionDomainRuns:       historySpec(RetentionDomainRuns, "created_at", "", domainRunOld),
		RetentionForgeDeployments: historySpec(RetentionForgeDeployments, "created_at", "", forgeDeploymentOld),
		RetentionFixitAttempts:    historySpec(RetentionFixitAttempts, "at", "", fixitAttemptOld),
		RetentionDeploySummaries:  historySpec(RetentionDeploySummaries, "created_at", "", deploySummaryOld),
		RetentionLoginLinks:       historySpec(RetentionLoginLinks, "created_at", "", loginLinkOld),
		RetentionSessionLinks:     historySpec(RetentionSessionLinks, "created_at", "", sessionLinkOld),
		RetentionSessionActivity:  activity,
		RetentionRehydrateRuns:    rehydrate,
		RetentionTeamEvents:       historySpec(RetentionTeamEvents, "created_at", "", teamEventOld),
		RetentionSilences:         silences,
	} {
		retentionTables[t] = spec
	}
}

// HistoryTable is one history table in the space report. Target, Mode, Days and Covered are
// filled by the API layer, which knows the cleanup rules.
type HistoryTable struct {
	Table  string     `json:"table"`
	Rows   int64      `json:"rows"`
	Bytes  int64      `json:"bytes"`
	Oldest *time.Time `json:"oldest,omitempty"`
	Target string     `json:"target"`
	Mode   string     `json:"mode"`
	Days   int        `json:"days"`
	// Covered means the rule is on with a window, so scheduled runs delete old rows.
	Covered bool `json:"covered"`
}

// HistoryUsage measures the given history tables with their indexes, leaving out empty ones.
func (db *DB) HistoryUsage(ctx context.Context, tables []RetentionTable) ([]HistoryTable, error) {
	sizes := db.tableAndIndexBytes(ctx)
	out := []HistoryTable{}
	for _, t := range tables {
		st, err := db.RetentionStats(ctx, t)
		if err != nil {
			return nil, fmt.Errorf("store: history usage: %w", err)
		}
		if st.Rows == 0 {
			continue
		}
		h := HistoryTable{Table: string(t), Rows: st.Rows, Bytes: sizes[string(t)]}
		if !st.Oldest.IsZero() {
			oldest := st.Oldest
			h.Oldest = &oldest
		}
		out = append(out, h)
	}
	return out, nil
}

// tableAndIndexBytes is empty when the SQLite build lacks dbstat.
func (db *DB) tableAndIndexBytes(ctx context.Context) map[string]int64 {
	out := map[string]int64{}
	rows, err := db.DB.QueryContext(ctx, `SELECT COALESCE(m.tbl_name, d.name), SUM(d.pgsize) FROM dbstat d LEFT JOIN sqlite_master m ON m.name = d.name GROUP BY 1`)
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		var n int64
		if rows.Scan(&name, &n) == nil {
			out[name] = n
		}
	}
	if rows.Err() != nil {
		return map[string]int64{}
	}
	return out
}
