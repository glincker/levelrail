package store

import (
	"context"
	"strings"
	"testing"
)

// boundedHistoryTables are growing-table names that no retention rule lists, with what bounds them.
var boundedHistoryTables = map[string]string{
	"app_autoscale_events":          "trimmed to a count per app on insert",
	"app_command_runs":              "trimmed to a count per command on insert",
	"app_metric_samples":            "pruned by age with the metric window",
	"app_spend_cap_events":          "kept: one row per cap state change, removed with the app",
	"backup_target_size_samples":    "one row per target per day",
	"benchmark_runs":                "trimmed to a count",
	"build_runs":                    "trimmed to a count per app on insert",
	"cleanup_runs":                  "pruned by age by the cleanup center",
	"cutover_runs":                  "kept: started by an administrator",
	"database_branch_refresh_runs":  "trimmed to a count per branch",
	"database_provision_events":     "trimmed to the newest attempts per database",
	"database_sql_runs":             "trimmed to a count per schedule",
	"db_growth_samples":             "pruned by age",
	"db_upgrade_runs":               "kept: upgrade history is append only",
	"dek_rotation_runs":             "kept: one row per manual key rotation",
	"deploy_gate_runs":              "kept: one row per gated deploy decision",
	"disk_history_samples":          "pruned by age in internal/diskhistory",
	"external_database_backup_runs": "pruned by backup retention",
	"gameday_runs":                  "kept: started by an administrator",
	"gate_events":                   "pruned by age",
	"janitor_runs":                  "trimmed to a count",
	"network_device_snmp_samples":   "trimmed to a count per device",
	"node_cleanup_runs":             "trimmed to a count per node",
	"pipeline_runs":                 "pruned by the pipeline engine",
	"predeploy_container_runs":      "removed with the finished container",
	"release_group_runs":            "kept: one row per manual group release",
	"restart_events":                "trimmed to a count per service",
	"scheduled_task_runs":           "pruned per task by count and age",
	"service_hook_runs":             "one row per service and hook",
	"service_predeploy_runs":        "kept: one small row per release, stops a command running twice",
	"service_release_runs":          "kept: one row per service and image, stops a command running twice",
	"sleep_events":                  "trimmed to a count per service",
	"template_upgrade_runs":         "trimmed to a count per app",
	"theauth_audit_events":          "kept: audit record",
}

// A table that grows with use needs a retention rule or a stated reason to keep it.
func TestHistoryTablesHaveRetentionDecision(t *testing.T) {
	db := openTestDB(t)
	decided := map[string]bool{}
	for table := range retentionTables {
		decided[string(table)] = true
	}
	for _, spec := range cleanupTables {
		decided[spec.table] = true
	}
	for _, d := range attemptDependents {
		decided[d.table] = true
	}
	rows, err := db.QueryContext(context.Background(), `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		grows := strings.HasSuffix(name, "_runs") || strings.HasSuffix(name, "_events") || strings.HasSuffix(name, "_samples")
		if grows && !decided[name] && boundedHistoryTables[name] == "" {
			t.Errorf("table %s has no retention rule; add one or list why it is kept", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list tables: %v", err)
	}
}
