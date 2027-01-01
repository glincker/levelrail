package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrServiceNotFound is returned by GetDesiredService when no service
// has that name.
var ErrServiceNotFound = errors.New("store: service not found")

// ErrServiceVolumeNotFound is returned by ResolveServiceVolumeDockerName
// when serviceName has no volume by that logical name.
var ErrServiceVolumeNotFound = errors.New("store: service volume not found")

// ServiceVolumeDockerName finds svc's Docker volume for the logical name
// volumeName by stripping the fixed "app-<svc>-" prefix deploy applies. Exact
// prefix stripping, so logical names containing "-" are never misparsed.
func ServiceVolumeDockerName(svc DesiredService, volumeName string) (string, bool) {
	for _, v := range svc.Volumes {
		if v.Name == ServiceVolumeName(svc.Name, volumeName) {
			return v.Name, true
		}
	}
	return "", false
}

// ServiceVolumeName is the Docker volume name for a service's logical volume.
// Two services can map to one name ("a" with "b-c" and "a-b" with "c"), so
// callers that attach or touch data check ServiceVolumeOwnerConflict too.
func ServiceVolumeName(serviceName, logicalName string) string {
	return "app-" + serviceName + "-" + logicalName
}

// ServiceVolumeOwnerConflict returns another service in all that already holds
// the Docker volume dockerName, so a volume is never shared by name collision.
func ServiceVolumeOwnerConflict(all []DesiredService, owner, dockerName string) (string, bool) {
	appID := ""
	for _, s := range all {
		if s.Name == owner {
			appID = s.AppID
			break
		}
	}
	return ServiceVolumeOwnerConflictInApp(all, owner, appID, dockerName)
}

// ServiceVolumeOwnerConflictInApp is ServiceVolumeOwnerConflict for an owner
// not yet stored: services of the same compose app may share a volume.
func ServiceVolumeOwnerConflictInApp(all []DesiredService, owner, appID, dockerName string) (string, bool) {
	for _, other := range all {
		if other.Name == owner || (appID != "" && other.AppID == appID) {
			continue
		}
		for _, v := range other.Volumes {
			if v.Name == dockerName {
				return other.Name, true
			}
		}
	}
	return "", false
}

// ResolveServiceVolumeDockerName looks up serviceName and resolves
// volumeName to its real Docker volume name, the single DB-round-trip
// convenience ServiceVolumeDockerName's own callers that don't already
// have a DesiredService in hand need (internal/backup.Scheduler's own
// per-tick volume evaluation).
func (db *DB) ResolveServiceVolumeDockerName(ctx context.Context, serviceName, volumeName string) (string, error) {
	svc, err := db.GetDesiredService(ctx, serviceName)
	if err != nil {
		return "", err
	}
	dockerName, ok := ServiceVolumeDockerName(*svc, volumeName)
	if !ok {
		return "", ErrServiceVolumeNotFound
	}
	return dockerName, nil
}

// GetDesiredService returns the desired state for name, or
// ErrServiceNotFound if no such service has been saved.
func (db *DB) GetDesiredService(ctx context.Context, name string) (*DesiredService, error) {
	row := db.reader().QueryRowContext(ctx, `
		SELECT `+desiredServiceColumns+`
		FROM desired_services
		WHERE name = ?
	`, name)

	svc, err := scanDesiredService(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrServiceNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get desired service %q: %w", name, err)
	}
	return svc, nil
}

// ListDesiredServices returns every saved service, ordered by name.
func (db *DB) ListDesiredServices(ctx context.Context) ([]DesiredService, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+desiredServiceColumns+`
		FROM desired_services
		WHERE kind <> 'ci'
		ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list desired services: %w", err)
	}
	return collectDesiredServices(rows)
}

// ListDesiredServicesByNode returns every saved service currently
// placed on nodeID, ordered by name. Node drain
// (internal/api's handleDrainNode) uses this to find what to move off a
// node before it's removed, and handleDeleteNode uses it as the guard
// that makes node deletion refuse to run while placements remain.
// nodeID="" (the local-node sentinel, see DesiredService.NodeID's own
// doc comment) is a valid argument, matching every other node_id
// comparison in this package.
func (db *DB) ListDesiredServicesByNode(ctx context.Context, nodeID string) ([]DesiredService, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+desiredServiceColumns+`
		FROM desired_services
		WHERE node_id = ? AND kind <> 'ci'
		ORDER BY name
	`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("store: list desired services for node %q: %w", nodeID, err)
	}
	return collectDesiredServices(rows)
}

// ListDesiredServicesByProject returns every saved service filed under
// projectID, ordered by name, the project-kind counterpart to
// ListDesiredServicesByNode. Used by handleStopProject/handleStartProject
// (internal/api/project_stop_start.go) and internal/api's bulk-restart
// endpoint to find every app in a project without listing every service.
func (db *DB) ListDesiredServicesByProject(ctx context.Context, projectID string) ([]DesiredService, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+desiredServiceColumns+`
		FROM desired_services
		WHERE project_id = ? AND kind <> 'ci'
		ORDER BY name
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list desired services for project %q: %w", projectID, err)
	}
	return collectDesiredServices(rows)
}

// ListDesiredServicesByEnvironment returns every saved service tagged
// with environmentID, ordered by name, the environment-kind counterpart
// to ListDesiredServicesByProject above. Used by
// internal/api/environment_clone.go to find what a "clone environment"
// operation copies, without listing every service and filtering
// in-memory the way promote.go's own findPromotionCandidates still does
// for its narrower single-app lookup.
func (db *DB) ListDesiredServicesByEnvironment(ctx context.Context, environmentID string) ([]DesiredService, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+desiredServiceColumns+`
		FROM desired_services
		WHERE environment_id = ? AND kind <> 'ci'
		ORDER BY name
	`, environmentID)
	if err != nil {
		return nil, fmt.Errorf("store: list desired services for environment %q: %w", environmentID, err)
	}
	return collectDesiredServices(rows)
}

// collectDesiredServices drains and closes rows of desiredServiceColumns.
func collectDesiredServices(rows *sql.Rows) ([]DesiredService, error) {
	defer func() { _ = rows.Close() }()
	var out []DesiredService
	for rows.Next() {
		svc, err := scanDesiredService(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan desired service row: %w", err)
		}
		out = append(out, *svc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate desired service rows: %w", err)
	}
	return out, nil
}

// releaseServiceInstance ends an app's identity. Its backups outlive it as unowned rows: root can
// still restore them, a newcomer of the name never inherits them.
func releaseServiceInstance(ctx context.Context, tx *sql.Tx, name string) error {
	for _, q := range []string{
		`UPDATE backup_history SET instance_id = '' WHERE resource_kind = 'volume' AND service_name = ?1
			AND instance_id = (SELECT instance_id FROM service_instances WHERE name = ?1)`,
		`UPDATE compose_service_backup_runs SET instance_id = ''
			WHERE instance_id = (SELECT instance_id FROM service_instances WHERE name = ?1)`,
		`DELETE FROM service_instances WHERE name = ?1`,
	} {
		if _, err := tx.ExecContext(ctx, q, name); err != nil {
			return fmt.Errorf("release app instance: %w", err)
		}
	}
	return nil
}

// SetServiceDeletedHook installs a callback run once a service's delete has committed.
func (db *DB) SetServiceDeletedHook(f func(name string)) { db.deletedHook.Store(&f) }

// DeleteDesiredService removes a service's desired state and returns
// ErrServiceNotFound if it does not exist. It does not stop running
// containers; converging to zero is the reconciler's job.
func (db *DB) DeleteDesiredService(ctx context.Context, name string) error {
	tx, passed, err := db.beginGuarded(ctx)
	if err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := syncProjectOfLastMember(ctx, tx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if err := settleDomainWindowsTx(ctx, tx, `SELECT domain FROM service_domains WHERE service_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM desired_services WHERE name = ?`, name)
	if err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete desired service %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrServiceNotFound
	}
	// A new app of this name must never inherit a waived guardrail.
	if _, err := tx.ExecContext(ctx, `DELETE FROM policy_exceptions WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear policy exceptions: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM statement_snapshots WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear statement snapshots: %w", name, err)
	}
	// A recreated app of the same name, in any org, starts with no bindings.
	if err := forgetBindingTarget(ctx, tx, BindingTargetApp, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if err := forgetProjectGroupMember(ctx, tx, ProjectGroupKindApp, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	// A new app of this name must not start out published, least of all publicly.
	if _, err := tx.ExecContext(ctx, `DELETE FROM tailscale_serves WHERE app = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear tailscale serve: %w", name, err)
	}
	// In the same step as the app itself, so a new app of this name can never start on the old one's settings.
	if _, err := tx.ExecContext(ctx, `DELETE FROM released_settings WHERE service_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear released settings: %w", name, err)
	}
	// Submissions cascade from forms; a crash must not leave them for a new app of this name.
	if _, err := tx.ExecContext(ctx, `DELETE FROM forms WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear forms: %w", name, err)
	}
	// A soft delete keeps history for a restore; the name stays reserved so no new app inherits it.
	if !revisionsKept(ctx) {
		if err := releaseServiceInstance(ctx, tx, name); err != nil {
			return fmt.Errorf("store: delete desired service %q: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM app_share_mounts WHERE service_name = ?`, name); err != nil {
			return fmt.Errorf("store: delete desired service %q: clear share mounts: %w", name, err)
		}
		if err := dropAppRevisions(ctx, tx, name); err != nil {
			return fmt.Errorf("store: delete desired service %q: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM repair_sessions WHERE app = ?`, name); err != nil {
			return fmt.Errorf("store: delete desired service %q: clear repair sessions: %w", name, err)
		}
		if err := dropFunctionCalls(ctx, tx, name); err != nil {
			return fmt.Errorf("store: delete desired service %q: %w", name, err)
		}
	}
	// Whatever route removed the app, tokens scoped to its name must not carry over to a new one.
	if err := invalidateSiteScopes(ctx, tx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	passed()
	if hook := db.deletedHook.Load(); hook != nil {
		(*hook)(name)
	}
	// A recreated app of the same name must not inherit the old commit order.
	if _, err := db.ExecContext(ctx, `DELETE FROM deploy_cursors WHERE service_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear deploy cursor: %w", name, err)
	}
	if err := db.ReleaseImageRepos(ctx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM deploy_freeze_windows WHERE scope = ?`, DeployFreezeScopeApp(name)); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear freeze windows: %w", name, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM restart_quarantine WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear restart quarantine: %w", name, err)
	}
	if err := db.SetProvenRelease(ctx, name, ""); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM app_expiry WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear app expiry: %w", name, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM app_restart_schedule WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear restart schedule: %w", name, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM app_links WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: clear app links: %w", name, err)
	}
	if err := db.DeleteAppTimelineData(ctx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if err := db.DeleteRestartEvents(ctx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if err := db.DeleteDeployExits(ctx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if err := db.DeleteAppSleep(ctx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if err := db.DeleteRolloutProgress(ctx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if err := db.DeleteDeployAttemptsForService(ctx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if err := db.DeleteAppVitals(ctx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	if err := db.DeleteEgressDryRun(ctx, name); err != nil {
		return fmt.Errorf("store: delete desired service %q: %w", name, err)
	}
	return db.noteAppChange(ctx, name)
}

// LocalImageID is ImageID when it still belongs to the current Image.
func (s DesiredService) LocalImageID() string {
	if s.ImageIDRef != "" && s.ImageIDRef == s.Image {
		return s.ImageID
	}
	return ""
}
