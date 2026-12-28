package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// appNameSettings are settings keyed by app name with no foreign key or trigger, so nothing else removes them.
// app_lan_open stays out: its row names the firewall rule the expiry sweep still has to close.
// environment_binding_history is an append only audit trail. Secret branch overrides stay out: DeleteAppAccessGrants reads them to erase their ciphertext.
var appNameSettings = []struct{ table, column, extra string }{
	{"app_predeploy_snapshot_settings", "app", ""},
	{"build_cache_settings", "app_name", ""},
	{"log_archive_policies", "app_name", " AND app_name <> ''"},
	{"app_auto_host_optout", "app_name", ""},
	{"app_build_runner", "app_name", ""},
	{"app_context_config", "app_name", ""},
	{"app_credential_brokers", "app", ""},
	{"app_github_actions", "service_name", ""},
	{"app_k8s_targets", "app", ""},
	{"app_login_gate", "app", ""},
	{"app_pools", "app", ""},
	{"app_protection", "app_name", ""},
	{"app_publish_locks", "service_name", ""},
	{"app_schedules", "service_name", ""},
	{"app_warm", "app", ""},
	{"backup_owed_post_hooks", "service_name", ""},
	{"base_image_auto_rebuilds", "app_name", ""},
	{"branch_deploy_settings", "app_name", ""},
	{"canary_policies", "service_name", ""},
	{"database_seed_grants", "app_name", ""},
	{"deploy_safety_settings", "service_name", ""},
	{"deploy_smoke_settings", "service_name", ""},
	{"environment_bindings", "app", ""},
	{"function_capture", "service_name", ""},
	{"function_settings", "service_name", ""},
	{"held_builds", "service_name", ""},
	{"iac_export_targets", "app", ""},
	{"image_parts", "app_name", " AND NOT EXISTS (SELECT 1 FROM desired_services s WHERE s.image = image_parts.tag AND s.name <> image_parts.app_name)"},
	{"pipeline_sync", "app_name", ""},
	{"preview_app_settings", "app_name", ""},
	{"preview_env_excludes", "service_name", ""},
	{"rollout_policies", "service_name", ""},
	{"scheduled_deploys", "service_name", " AND status = '" + ScheduledDeployPending + "'"},
	{"secret_requests", "app_name", ""},
	{"service_branch_env_overrides", "service_name", " AND is_secret = 0"},
	{"split_tests", "app_name", ""},
	{"storage_bucket_bindings", "app_name", ""},
}

// dropAppSettings removes the settings of one app whose name is being freed for good.
func dropAppSettings(ctx context.Context, tx *sql.Tx, name string) error {
	// ref: 02f91539c9c7
	return dropAppSettingsWhere(ctx, tx, `= ?`, name)
}

// dropAppGroupSettings is dropAppSettings for every service an apps row delete will cascade to.
func dropAppGroupSettings(ctx context.Context, tx *sql.Tx, appID string) error {
	return dropAppSettingsWhere(ctx, tx, `IN (SELECT name FROM desired_services WHERE app_id = ?)`, appID)
}

func dropAppSettingsWhere(ctx context.Context, tx *sql.Tx, match, arg string) error {
	if err := dropAppPipelines(ctx, tx, match, arg); err != nil {
		return err
	}
	//nolint:gosec // match is a constant from this file
	if _, err := tx.ExecContext(ctx, `DELETE FROM split_test_stats WHERE test_id IN (SELECT id FROM split_tests WHERE app_name `+match+`)`, arg); err != nil {
		return fmt.Errorf("split test stats: %w", err)
	}
	for _, s := range appNameSettings {
		//nolint:gosec // every fragment is a constant from this file
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.table+` WHERE `+s.column+` `+match+s.extra, arg); err != nil {
			return fmt.Errorf("%s: %w", s.table, err)
		}
	}
	return cancelPromotionsFrom(ctx, tx, match, arg)
}

// cancelPromotionsFrom stops pending promotions out of a freed name, so a new app of that name is never their source.
// The rows stay: they belong to the target app, which should see why nothing ran.
func cancelPromotionsFrom(ctx context.Context, tx *sql.Tx, match, arg string) error {
	now := tsString(time.Now())
	//nolint:gosec // match is a constant from this file
	if _, err := tx.ExecContext(ctx, `UPDATE scheduled_deploys SET status = ?, reason = ?, updated_at = ?, finished_at = ?, promote_env = ''
		WHERE status = ? AND source_app `+match,
		ScheduledDeployCanceled, "the source app was deleted", now, now, ScheduledDeployPending, arg); err != nil {
		return fmt.Errorf("scheduled promotions: %w", err)
	}
	return nil
}

// dropAppPipelines removes app scoped pipelines with their webhook secrets; runs cascade, project and instance pipelines stay.
func dropAppPipelines(ctx context.Context, tx *sql.Tx, match, arg string) error {
	owned := ` FROM pipelines WHERE scope = '` + PipelineScopeApp + `' AND app_name ` + match
	//nolint:gosec // built from constants of this file, the app name is bound
	rows, err := tx.QueryContext(ctx, `SELECT id`+owned, arg)
	if err != nil {
		return fmt.Errorf("pipelines: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("pipelines: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("pipelines: %w", err)
	}
	for _, id := range ids {
		if err := deleteServiceSecretsTx(ctx, tx, PipelineWebhookSecretsKey(id)); err != nil {
			return err
		}
	}
	//nolint:gosec // built from constants of this file
	if _, err := tx.ExecContext(ctx, `DELETE`+owned, arg); err != nil {
		return fmt.Errorf("pipelines: %w", err)
	}
	return nil
}

// dropStrayPredeploySettings clears settings older versions left for apps that are neither live nor restorable.
func dropStrayPredeploySettings(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_predeploy_snapshot_settings
		WHERE app NOT IN (SELECT name FROM desired_services)
		  AND app NOT IN (SELECT name FROM recently_deleted WHERE kind = ?)`, RecentlyDeletedApp); err != nil {
		return fmt.Errorf("stray predeploy settings: %w", err)
	}
	return nil
}

// notInUndoWindow keeps a deleted app that only waits for an undo from pinning a target.
func notInUndoWindow(column string) string {
	return ` AND NOT (` + column + ` IN (SELECT name FROM recently_deleted WHERE kind = '` + RecentlyDeletedApp + `')
		AND ` + column + ` NOT IN (SELECT name FROM desired_services))`
}
