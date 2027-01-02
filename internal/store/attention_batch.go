package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// queryJSONKeys runs query with keys bound as its first parameter in JSON form, feeding every row to scan.
func (db *DB) queryJSONKeys(ctx context.Context, keys any, scan func(func(...any) error) error, query string, args ...any) error {
	// ref: 4f4338c891c2
	raw, err := json.Marshal(keys)
	if err != nil {
		return fmt.Errorf("encode keys: %w", err)
	}
	rows, err := db.reader().QueryContext(ctx, query, append([]any{string(raw)}, args...)...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

func scanBackupKeyRow(scan func(...any) error) (BackupHistory, error) {
	var h BackupHistory
	err := scan(&h.DatabaseName, &h.ServiceName, &h.VolumeName, &h.Status, &h.StartedAt)
	return h, err
}

// RecentDatabaseBackups is ListBackupHistory for many databases in one query; only Status, StartedAt and the names are set.
func (db *DB) RecentDatabaseBackups(ctx context.Context, names []string, limit int) (map[string][]BackupHistory, error) {
	out := make(map[string][]BackupHistory, len(names))
	if len(names) == 0 {
		return out, nil
	}
	err := db.queryJSONKeys(ctx, names, func(scan func(...any) error) error {
		h, err := scanBackupKeyRow(scan)
		if err == nil {
			out[h.DatabaseName] = append(out[h.DatabaseName], h)
		}
		return err
	}, `
		SELECT database_name, service_name, volume_name, status, started_at FROM (
			SELECT database_name, service_name, volume_name, status, started_at,
				ROW_NUMBER() OVER (PARTITION BY database_name ORDER BY started_at DESC) AS rn
			FROM backup_history WHERE database_name IN (SELECT value FROM json_each(?))
		) WHERE rn <= ? ORDER BY database_name, rn`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: recent database backups: %w", err)
	}
	return out, nil
}

// ServiceVolumeKey names one volume of one app.
type ServiceVolumeKey struct {
	Service string `json:"s"`
	Volume  string `json:"v"`
}

// RecentServiceVolumeBackups is ListServiceVolumeBackupHistory for many volumes in one query; only Status, StartedAt
// and the names are set.
func (db *DB) RecentServiceVolumeBackups(ctx context.Context, keys []ServiceVolumeKey, limit int) (map[ServiceVolumeKey][]BackupHistory, error) {
	out := make(map[ServiceVolumeKey][]BackupHistory, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	hidden := hiddenCopyMarker(ctx)
	err := db.queryJSONKeys(ctx, keys, func(scan func(...any) error) error {
		h, err := scanBackupKeyRow(scan)
		if err == nil {
			k := ServiceVolumeKey{Service: h.ServiceName, Volume: h.VolumeName}
			out[k] = append(out[k], h)
		}
		return err
	}, `
		SELECT database_name, service_name, volume_name, status, started_at FROM (
			SELECT b.database_name, b.service_name, b.volume_name, b.status, b.started_at,
				ROW_NUMBER() OVER (PARTITION BY b.service_name, b.volume_name ORDER BY b.started_at DESC) AS rn
			FROM json_each(?) k
			JOIN backup_history b ON b.resource_kind = 'volume'
				AND b.service_name = json_extract(k.value, '$.s') AND b.volume_name = json_extract(k.value, '$.v')
			WHERE (b.instance_id = COALESCE((SELECT instance_id FROM service_instances WHERE name = b.service_name), '-') OR (? AND b.instance_id = ''))
				AND (? = '' OR instr(b.object_key, ?) = 0)
		) WHERE rn <= ? ORDER BY service_name, volume_name, rn`, legacyBackupsAllowed(ctx), hidden, hidden, limit)
	if err != nil {
		return nil, fmt.Errorf("store: recent volume backups: %w", err)
	}
	return out, nil
}

// ComposeServiceKey names one database service of one compose app.
type ComposeServiceKey struct {
	App     string `json:"a"`
	Service string `json:"s"`
}

// RecentComposeBackupRuns is ListComposeServiceBackupRuns for many services in one query; only App, Service, Status and
// StartedAt are set.
func (db *DB) RecentComposeBackupRuns(ctx context.Context, keys []ComposeServiceKey, limit int) (map[ComposeServiceKey][]ComposeServiceBackupRun, error) {
	out := make(map[ComposeServiceKey][]ComposeServiceBackupRun, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	err := db.queryJSONKeys(ctx, keys, func(scan func(...any) error) error {
		var r ComposeServiceBackupRun
		if err := scan(&r.App, &r.Service, &r.Status, &r.StartedAt); err != nil {
			return err
		}
		k := ComposeServiceKey{App: r.App, Service: r.Service}
		out[k] = append(out[k], r)
		return nil
	}, `
		SELECT app, service, status, started_at FROM (
			SELECT r.app, r.service, r.status, r.started_at,
				ROW_NUMBER() OVER (PARTITION BY r.app, r.service ORDER BY r.started_at DESC, r.id DESC) AS rn
			FROM json_each(?) k
			JOIN compose_service_backup_runs r ON r.app = json_extract(k.value, '$.a') AND r.service = json_extract(k.value, '$.s')
			WHERE r.instance_id = `+composeInstanceSQL("r.app", "r.service")+` OR (? AND r.instance_id = '')
		) WHERE rn <= ? ORDER BY app, service, rn`, legacyBackupsAllowed(ctx), limit)
	if err != nil {
		return nil, fmt.Errorf("store: recent compose backup runs: %w", err)
	}
	return out, nil
}

// RecentExternalBackupRuns is ListExternalDatabaseBackupRuns for many databases in one query.
func (db *DB) RecentExternalBackupRuns(ctx context.Context, names []string, limit int) (map[string][]ExternalDatabaseBackupRun, error) {
	out := make(map[string][]ExternalDatabaseBackupRun, len(names))
	if len(names) == 0 {
		return out, nil
	}
	err := db.queryJSONKeys(ctx, names, func(scan func(...any) error) error {
		var r ExternalDatabaseBackupRun
		err := scan(&r.ID, &r.Name, &r.TargetID, &r.ObjectKey, &r.Codec, &r.EngineVersion, &r.Status, &r.SizeBytes,
			&r.Checksum, &r.Error, &r.StartedAt, &r.FinishedAt, &r.TestStatus, &r.TestDetail, &r.TestedAt)
		if err == nil {
			out[r.Name] = append(out[r.Name], r)
		}
		return err
	}, `
		SELECT `+externalBackupRunColumns+` FROM (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY name ORDER BY started_at DESC, id DESC) AS rn
			FROM external_database_backup_runs WHERE name IN (SELECT value FROM json_each(?))
		) WHERE rn <= ? ORDER BY name, rn`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: recent external backup runs: %w", err)
	}
	return out, nil
}

// CountDatabaseSQLRunFailuresFor is CountDatabaseSQLRunFailures for many schedules in one query; schedules without a
// failure in a row may be absent.
func (db *DB) CountDatabaseSQLRunFailuresFor(ctx context.Context, scheduleIDs []string, limit int) (map[string]int, error) {
	out := make(map[string]int, len(scheduleIDs))
	if len(scheduleIDs) == 0 {
		return out, nil
	}
	err := db.queryJSONKeys(ctx, scheduleIDs, func(scan func(...any) error) error {
		var id string
		var n int
		err := scan(&id, &n)
		out[id] = n
		return err
	}, `
		SELECT schedule_id, COALESCE(MIN(CASE WHEN status = ?5 THEN pos END) - 1, COUNT(*)) FROM (
			SELECT schedule_id, status, ROW_NUMBER() OVER (PARTITION BY schedule_id ORDER BY due_at DESC, started_at DESC) AS pos
			FROM database_sql_runs
			WHERE schedule_id IN (SELECT value FROM json_each(?1)) AND status NOT IN (?2, ?3, ?4)
		) WHERE pos <= ?6 GROUP BY schedule_id`, SQLRunRunning, SQLRunSkipped, SQLRunMissed, SQLRunSucceeded, limit)
	if err != nil {
		return nil, fmt.Errorf("store: count failed sql runs: %w", err)
	}
	return out, nil
}

// DatabaseSQLChangesInDoubt is DatabaseSQLChangeInDoubt for many schedules in one query; only schedules in doubt are set.
func (db *DB) DatabaseSQLChangesInDoubt(ctx context.Context, scheduleIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(scheduleIDs) == 0 {
		return out, nil
	}
	err := db.queryJSONKeys(ctx, scheduleIDs, func(scan func(...any) error) error {
		var id string
		err := scan(&id)
		out[id] = true
		return err
	}, `
		SELECT s.id FROM database_sql_schedules s
		WHERE s.id IN (SELECT value FROM json_each(?)) AND s.writes AND `+lastSQLRunStatus+` IN (?, ?)`,
		SQLRunRunning, SQLRunSkipped, SQLRunMissed, SQLRunUnknown, SQLRunInterrupted)
	if err != nil {
		return nil, fmt.Errorf("store: sql changes in doubt: %w", err)
	}
	return out, nil
}

// LatestStatusWebhookErrors gives, per webhook, the newest non empty error among its last scan deliveries, in one query.
func (db *DB) LatestStatusWebhookErrors(ctx context.Context, webhookIDs []string, scanDepth int) (map[string]string, error) {
	out := make(map[string]string, len(webhookIDs))
	if len(webhookIDs) == 0 {
		return out, nil
	}
	err := db.queryJSONKeys(ctx, webhookIDs, func(scan func(...any) error) error {
		var id, msg string
		if err := scan(&id, &msg); err != nil {
			return err
		}
		if _, seen := out[id]; !seen {
			out[id] = msg
		}
		return nil
	}, `
		SELECT webhook_id, last_error FROM (
			SELECT webhook_id, last_error, ROW_NUMBER() OVER (PARTITION BY webhook_id ORDER BY created_at DESC, id DESC) AS rn
			FROM status_webhook_deliveries WHERE webhook_id IN (SELECT value FROM json_each(?))
		) WHERE rn <= ? AND last_error != '' ORDER BY webhook_id, rn`, scanDepth)
	if err != nil {
		return nil, fmt.Errorf("store: latest status webhook errors: %w", err)
	}
	return out, nil
}
