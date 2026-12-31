package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ListPolicyIDsForPrincipals returns the attached policy ids of many principals of one type in one
// query, each ordered by policy name like ListPoliciesForPrincipal.
func (db *DB) ListPolicyIDsForPrincipals(ctx context.Context, principalType string, principalIDs []string) (map[string][]string, error) {
	// ref: 6d3819286a65
	out := make(map[string][]string, len(principalIDs))
	if len(principalIDs) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(principalIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode principal ids: %w", err)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT a.principal_id, p.id
		FROM iam_policies p
		JOIN iam_policy_attachments a ON a.policy_id = p.id
		WHERE a.principal_type = ? AND a.principal_id IN (SELECT value FROM json_each(?))
		ORDER BY p.name
	`, principalType, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: list policies for %s principals: %w", principalType, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var pid, policyID string
		if err := rows.Scan(&pid, &policyID); err != nil {
			return nil, fmt.Errorf("store: scan principal policy row: %w", err)
		}
		out[pid] = append(out[pid], policyID)
	}
	return out, rows.Err()
}

// EnvironmentRefsOfApps returns the environment tag of each named service in one query; untagged or
// unknown services are absent from the map.
func (db *DB) EnvironmentRefsOfApps(ctx context.Context, names []string) (map[string]*EnvironmentRef, error) {
	out := make(map[string]*EnvironmentRef, len(names))
	if len(names) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: encode app names: %w", err)
	}
	rows, err := db.reader().QueryContext(ctx, `
		SELECT s.name, e.id, e.name, e.kind, e.scope, e.project_id, e.protected
		FROM desired_services s JOIN environments e ON e.id = s.environment_id
		WHERE s.name IN (SELECT value FROM json_each(?))`, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: environments of apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var app string
		var ref EnvironmentRef
		var protected int
		if err := rows.Scan(&app, &ref.ID, &ref.Name, &ref.Kind, &ref.Scope, &ref.ProjectID, &protected); err != nil {
			return nil, fmt.Errorf("store: scan app environment: %w", err)
		}
		ref.Protected = protected == 1
		out[app] = &ref
	}
	return out, rows.Err()
}

// ListPipelineJobsForRuns returns the jobs with steps of many runs in two queries, keyed by run id.
func (db *DB) ListPipelineJobsForRuns(ctx context.Context, runIDs []string) (map[string][]PipelineJob, error) {
	out := make(map[string][]PipelineJob, len(runIDs))
	if len(runIDs) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(runIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode run ids: %w", err)
	}
	jobs, err := db.readPipelineJobsIn(ctx, string(raw))
	if err != nil {
		return nil, err
	}
	steps, err := db.readPipelineStepsIn(ctx, string(raw))
	if err != nil {
		return nil, err
	}
	at := make(map[string]int, len(jobs))
	for i, j := range jobs {
		at[j.ID] = i
	}
	for _, s := range steps {
		if i, ok := at[s.JobID]; ok {
			jobs[i].Steps = append(jobs[i].Steps, s)
		}
	}
	for _, j := range jobs {
		out[j.RunID] = append(out[j.RunID], j)
	}
	return out, nil
}

// ListScheduledTasksForServices returns the scheduled tasks of many services in one query, each
// list oldest first like ListScheduledTasksForService.
func (db *DB) ListScheduledTasksForServices(ctx context.Context, names []string) (map[string][]ScheduledTask, error) {
	out := make(map[string][]ScheduledTask, len(names))
	if len(names) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: encode service names: %w", err)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT `+scheduledTaskColumns+`
		FROM scheduled_tasks
		WHERE service_name IN (SELECT value FROM json_each(?))
		ORDER BY created_at
	`, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: list scheduled tasks for services: %w", err)
	}
	tasks, err := scanScheduledTasks(rows)
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		out[t.ServiceName] = append(out[t.ServiceName], t)
	}
	return out, nil
}

// ListAttachmentsForPolicies returns the attachments of many policies in one query, each list
// ordered by creation time like ListAttachmentsForPolicy.
func (db *DB) ListAttachmentsForPolicies(ctx context.Context, policyIDs []string) (map[string][]PolicyAttachment, error) {
	out := make(map[string][]PolicyAttachment, len(policyIDs))
	if len(policyIDs) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(policyIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode policy ids: %w", err)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, policy_id, principal_type, principal_id, created_at
		FROM iam_policy_attachments WHERE policy_id IN (SELECT value FROM json_each(?)) ORDER BY created_at
	`, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: list attachments for policies: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var a PolicyAttachment
		var createdAt string
		if err := rows.Scan(&a.ID, &a.PolicyID, &a.PrincipalType, &a.PrincipalID, &createdAt); err != nil {
			return nil, fmt.Errorf("store: scan policy attachment row: %w", err)
		}
		t, err := time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, fmt.Errorf("store: parse policy attachment created_at: %w", err)
		}
		a.CreatedAt = t
		out[a.PolicyID] = append(out[a.PolicyID], a)
	}
	return out, rows.Err()
}

// LatestBackupDrillsForDatabases returns the newest drill of each named database in one query, skipping canceled ones;
// databases without a drill are absent.
func (db *DB) LatestBackupDrillsForDatabases(ctx context.Context, names []string) (map[string]BackupDrill, error) {
	out := make(map[string]BackupDrill, len(names))
	if len(names) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: encode database names: %w", err)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT `+backupDrillColumns+` FROM (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY database_name ORDER BY started_at DESC) AS rn
			FROM backup_drills WHERE canceled_at = '' AND database_name IN (SELECT value FROM json_each(?))
		) WHERE rn = 1
	`, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: latest backup drills: %w", err)
	}
	defer func() { _ = rows.Close() }()
	drills, err := scanBackupDrills(rows)
	if err != nil {
		return nil, err
	}
	for _, d := range drills {
		out[d.DatabaseName] = d
	}
	return out, nil
}

var allGitSourcesSQL = strings.Replace(selectGitSource, "WHERE service_name = ?", "", 1)

// ListFullGitSources is GetGitSource for every connected source, in two queries.
func (db *DB) ListFullGitSources(ctx context.Context) ([]GitSource, error) {
	rows, err := db.reader().QueryContext(ctx, allGitSourcesSQL)
	if err != nil {
		return nil, fmt.Errorf("store: list full git sources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []GitSource
	at := map[string]int{}
	for rows.Next() {
		g, err := scanGitSource(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: list full git sources: scan: %w", err)
		}
		at[g.ServiceName] = len(out)
		out = append(out, *g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list full git sources: %w", err)
	}
	inputs, err := db.reader().QueryContext(ctx, `SELECT service_name, args, secrets FROM git_source_build_inputs`)
	if err != nil {
		return nil, fmt.Errorf("store: list build inputs: %w", err)
	}
	defer func() { _ = inputs.Close() }()
	for inputs.Next() {
		var name, args, secrets string
		if err := inputs.Scan(&name, &args, &secrets); err != nil {
			return nil, fmt.Errorf("store: list build inputs: scan: %w", err)
		}
		i, ok := at[name]
		if !ok {
			continue
		}
		if err := json.Unmarshal([]byte(args), &out[i].BuildArgs); err != nil {
			return nil, fmt.Errorf("store: build inputs of %q: decode args: %w", name, err)
		}
		if err := json.Unmarshal([]byte(secrets), &out[i].BuildSecrets); err != nil {
			return nil, fmt.Errorf("store: build inputs of %q: decode secrets: %w", name, err)
		}
	}
	return out, inputs.Err()
}

// ListAppScheduleHistoryForServices is ListAppScheduleHistory for many services in one query.
func (db *DB) ListAppScheduleHistoryForServices(ctx context.Context, names []string, limit int) (map[string][]AppScheduleHistoryEntry, error) {
	out := make(map[string][]AppScheduleHistoryEntry, len(names))
	if len(names) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: encode service names: %w", err)
	}
	rows, err := db.reader().QueryContext(ctx, `
		SELECT id, service_name, scheduled_for, fired_at, status, reason, created_at FROM (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY service_name ORDER BY fired_at DESC, id DESC) AS rn
			FROM app_schedule_history WHERE service_name IN (SELECT value FROM json_each(?))
		) WHERE rn <= ? ORDER BY service_name, rn
	`, string(raw), limit)
	if err != nil {
		return nil, fmt.Errorf("store: list app schedule history for services: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var e AppScheduleHistoryEntry
		var scheduledFor, firedAt, createdAt string
		if err := rows.Scan(&e.ID, &e.ServiceName, &scheduledFor, &firedAt, &e.Status, &e.Reason, &createdAt); err != nil {
			return nil, fmt.Errorf("store: scan app schedule history: %w", err)
		}
		if e.ScheduledFor, err = time.Parse(time.RFC3339Nano, scheduledFor); err != nil {
			return nil, fmt.Errorf("parse scheduled_for: %w", err)
		}
		if e.FiredAt, err = time.Parse(time.RFC3339Nano, firedAt); err != nil {
			return nil, fmt.Errorf("parse fired_at: %w", err)
		}
		if e.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt); err != nil {
			return nil, fmt.Errorf("parse created_at: %w", err)
		}
		out[e.ServiceName] = append(out[e.ServiceName], e)
	}
	return out, rows.Err()
}

// DatabaseProvisionLog is a database's newest provisioning attempt and its events in order.
type DatabaseProvisionLog struct {
	AttemptID string
	Events    []DatabaseProvisionEvent
}

// LatestDatabaseProvisionAttempts is LatestDatabaseProvisionAttempt for many databases in one query.
func (db *DB) LatestDatabaseProvisionAttempts(ctx context.Context, names []string) (map[string]DatabaseProvisionLog, error) {
	out := make(map[string]DatabaseProvisionLog, len(names))
	if len(names) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: encode database names: %w", err)
	}
	rows, err := db.reader().QueryContext(ctx, `
		SELECT e.id, e.database_name, e.attempt_id, e.step, e.status, e.detail, e.current, e.total, e.at
		FROM database_provision_events e
		WHERE e.attempt_id IN (
			SELECT x.attempt_id FROM database_provision_events x WHERE x.id IN (
				SELECT MAX(id) FROM database_provision_events
				WHERE database_name IN (SELECT value FROM json_each(?)) GROUP BY database_name))
		ORDER BY e.id
	`, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: latest provision attempts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var e DatabaseProvisionEvent
		var at string
		if err := rows.Scan(&e.ID, &e.Database, &e.AttemptID, &e.Step, &e.Status, &e.Detail, &e.Current, &e.Total, &at); err != nil {
			return nil, fmt.Errorf("store: scan provision event: %w", err)
		}
		e.At, _ = time.Parse(time.RFC3339Nano, at)
		l := out[e.Database]
		l.AttemptID = e.AttemptID
		l.Events = append(l.Events, e)
		out[e.Database] = l
	}
	return out, rows.Err()
}

// LatestBackupsForDatabases returns the newest backup of each named database in one query;
// databases without a backup are absent.
func (db *DB) LatestBackupsForDatabases(ctx context.Context, names []string) (map[string]BackupHistory, error) {
	out := make(map[string]BackupHistory, len(names))
	if len(names) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: encode database names: %w", err)
	}
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+backupHistoryColumns+` FROM (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY database_name ORDER BY started_at DESC) AS rn
			FROM backup_history WHERE database_name IN (SELECT value FROM json_each(?))
		) WHERE rn = 1
	`, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: latest backups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	history, err := scanBackupHistoryRows(rows)
	if err != nil {
		return nil, fmt.Errorf("store: latest backups: %w", err)
	}
	for _, h := range history {
		out[h.DatabaseName] = h
	}
	return out, nil
}

// ListServicesByApps is ListServicesByApp for many apps in one query; apps without members are absent.
func (db *DB) ListServicesByApps(ctx context.Context, appIDs []string) (map[string][]DesiredService, error) {
	out := make(map[string][]DesiredService, len(appIDs))
	if len(appIDs) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(appIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode app ids: %w", err)
	}
	member := strings.Replace(appMemberFilter, "app_id = ?", "app_id IN (SELECT value FROM json_each(?))", 1)
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+desiredServiceColumns+`
		FROM desired_services
		WHERE `+member+`
		ORDER BY name
	`, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: list services for apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		svc, err := scanDesiredService(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan desired service row: %w", err)
		}
		out[svc.AppID] = append(out[svc.AppID], *svc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate desired service rows: %w", err)
	}
	return out, nil
}
