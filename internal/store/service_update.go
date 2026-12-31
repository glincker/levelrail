package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
)

// UpdateServiceNode reassigns svc to run on nodeID ("" for this control
// plane's own local node, per the placement migration's comment), the
// only way node_id ever changes: SaveDesiredService's own doc comment
// explains why it's deliberately excluded from that method's
// full-record-replace semantics.
func (db *DB) UpdateServiceNode(ctx context.Context, name, nodeID string) error {
	if err := db.moveServiceNode(ctx, name, nodeID); err != nil {
		return err
	}
	return db.noteAppChange(ctx, name)
}

// moveServiceNode sets node_id and bumps the fence in one transaction. A real move clears
// replica_nodes so the spread controller re-plans from the new home.
func (db *DB) moveServiceNode(ctx context.Context, name, nodeID string) error {
	tx, passed, err := db.beginGuarded(ctx)
	if err != nil {
		return fmt.Errorf("store: move service %s: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	tok, err := nextFenceEpoch(ctx, tx, fenceScopeService, 0)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE desired_services SET replica_nodes = CASE WHEN node_id IS NOT ? THEN '[]' ELSE replica_nodes END,
		node_id = ?, fence_token = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, nodeID, nodeID, tok, name)
	if err != nil {
		return fmt.Errorf("store: move service %s: %w", name, err)
	}
	if n, rerr := res.RowsAffected(); rerr != nil || n == 0 {
		return ErrServiceNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: move service %s: %w", name, err)
	}
	passed()
	return nil
}

// UpdateServiceProject reassigns svc to projectID, the only writer of
// project_id (see SaveDesiredService). Empty is stored as SQL NULL because
// the column is nullable, unlike node_id. The app group follows its members in the same transaction.
func (db *DB) UpdateServiceProject(ctx context.Context, name, projectID string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: update project for service %q: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	var appID string
	err = tx.QueryRowContext(ctx, `
		UPDATE desired_services SET project_id = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
		RETURNING COALESCE(app_id, '')
	`, sql.NullString{String: projectID, Valid: projectID != ""}, name).Scan(&appID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrServiceNotFound
	}
	if err != nil {
		return fmt.Errorf("store: update project for service %q: %w", name, err)
	}
	if err := syncAppProject(ctx, tx, appID); err != nil {
		return fmt.Errorf("store: update project for service %q: %w", name, err)
	}
	// Claims follow the app to its new team, so a later release is held for that team.
	var team string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(p.org_id, '`+DefaultTeamID+`')
		FROM desired_services r LEFT JOIN projects p ON p.id = r.project_id WHERE r.name = ?`, name).Scan(&team); err != nil {
		return fmt.Errorf("store: update project of %q: %w", name, err)
	}
	if err := revokeKeysOfMovingAppsTx(ctx, tx, team, `service_name = ?`, name); err != nil {
		return fmt.Errorf("store: update project of %q: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE service_domains SET team_id = ? WHERE service_name = ?`, team, name); err != nil {
		return fmt.Errorf("store: update project of %q: retag domains: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: update project for service %q: commit: %w", name, err)
	}
	return db.noteAppChange(ctx, name)
}

// UpdateServiceStorageTarget reassigns svc's storage credential source, the
// only writer of storage_target_id. Empty is stored as SQL NULL. The caller
// validates the target exists; this method just writes. A changed target
// latches env_dirty: a running container keeps the old bucket credentials.
func (db *DB) UpdateServiceStorageTarget(ctx context.Context, name, storageTargetID string) error {
	target := sql.NullString{String: storageTargetID, Valid: storageTargetID != ""}
	return db.updateServiceRow(ctx, "update storage target", name, `
		UPDATE desired_services
		SET env_dirty = CASE WHEN storage_target_id IS NOT ? THEN 1 ELSE env_dirty END,
			storage_target_id = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE name = ?
	`, target, target, name)
}

// UpdateServiceEgressPolicy replaces svc's egress allowlist as a whole
// (policy nil clears it), without SaveDesiredService's full-record replace.
func (db *DB) UpdateServiceEgressPolicy(ctx context.Context, name string, policy *ServiceEgressPolicy) error {
	return db.updateServiceJSONColumn(ctx, name, "egress policy", `
		UPDATE desired_services SET egress_policy = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, policy)
}

// UpdateServicePlacementRules replaces an app's tolerations and affinity as a
// whole, without SaveDesiredService's full-record replace.
func (db *DB) UpdateServicePlacementRules(ctx context.Context, name string, tj, aj json.RawMessage) error {
	return db.updateServiceRow(ctx, "update placement rules", name, `
		UPDATE desired_services SET tolerations = ?, affinity = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, string(tj), string(aj), name)
}

// UpdateServiceVolumes replaces svc's named-volume list as a whole,
// without SaveDesiredService's full-record replace: the dedicated
// dual-write path Volumes lacked until now, mirroring
// UpdateServiceEgressPolicy (app.yaml's volumes: block also sets this,
// via the ordinary SaveDesiredService replace). A nil slice persists as
// "[]", matching SaveDesiredService's own nil-to-empty handling, so a
// service with no volumes always reads back an empty slice, never nil.
func (db *DB) UpdateServiceVolumes(ctx context.Context, name string, volumes []ServiceVolume) error {
	if volumes == nil {
		volumes = []ServiceVolume{}
	}
	if err := db.CheckNewServiceVolumes(ctx, name, volumes); err != nil {
		return err
	}
	return db.updateServiceJSONColumn(ctx, name, "volumes", `
		UPDATE desired_services SET volumes = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, volumes)
}

// UpdateServiceHealth replaces svc's readiness/liveness config as a whole
// (health nil clears it), without SaveDesiredService's full-record replace.
func (db *DB) UpdateServiceHealth(ctx context.Context, name string, health *ServiceHealth) error {
	return db.updateServiceJSONColumn(ctx, name, "health", `
		UPDATE desired_services SET health = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, health)
}

// UpdateServiceHealthIf is UpdateServiceHealth for a row whose health is still
// expected. False means it changed, and nothing was written.
func (db *DB) UpdateServiceHealthIf(ctx context.Context, name string, expected, next *ServiceHealth) (bool, error) {
	var stored string
	err := db.QueryRowContext(ctx, `SELECT health FROM desired_services WHERE name = ?`, name).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrServiceNotFound
	}
	if err != nil {
		return false, fmt.Errorf("store: read health for service %q: %w", name, err)
	}
	// The stored key order can differ from Go's (json_set appends), so compare decoded and swap on the raw text.
	var current *ServiceHealth
	if err := json.Unmarshal([]byte(stored), &current); err != nil {
		return false, fmt.Errorf("store: decode health for service %q: %w", name, err)
	}
	if !reflect.DeepEqual(current, expected) {
		return false, nil
	}
	set, err := json.Marshal(next)
	if err != nil {
		return false, fmt.Errorf("store: marshal health for service %q: %w", name, err)
	}
	res, err := db.ExecContext(ctx, `UPDATE desired_services SET health = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ? AND health = ?`, string(set), name, stored)
	if err != nil {
		return false, fmt.Errorf("store: update health for service %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: update health for service %q: %w", name, err)
	}
	return n == 1, nil
}

// SetServiceSelfHealOverride writes only the operator switch, so a concurrent probe edit is never lost.
func (db *DB) SetServiceSelfHealOverride(ctx context.Context, name, override string) error {
	const object = `CASE WHEN json_valid(health) AND json_type(health) = 'object' THEN health ELSE '{}' END`
	const removed = `json_remove(` + object + `, '$.self_heal_override')`
	// An emptied object is stored as null so clearing the switch leaves the release fingerprint as it was.
	query := `UPDATE desired_services SET health = CASE WHEN ` + removed + ` = '{}' THEN 'null' ELSE ` + removed + ` END,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`
	args := []any{name}
	if override != "" {
		query = `UPDATE desired_services SET health = json_set(` + object + `, '$.self_heal_override', ?),
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`
		args = []any{override, name}
	}
	return db.updateServiceRow(ctx, "set self-heal override", name, query, args...)
}

func (db *DB) updateServiceJSONColumn(ctx context.Context, name, what, query string, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("store: update %s for service %q: marshal: %w", what, name, err)
	}
	return db.updateServiceRow(ctx, "update "+what, name, query, string(encoded), name)
}

// updateServiceRow runs one UPDATE keyed by service name and maps zero
// affected rows to ErrServiceNotFound.
func (db *DB) updateServiceRow(ctx context.Context, what, name, query string, args ...any) error {
	res, err := db.execGuarded(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: %s for service %q: %w", what, name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: %s for service %q: rows affected: %w", what, name, err)
	}
	if n == 0 {
		return ErrServiceNotFound
	}
	return nil
}

// UpdateServiceDatabaseAttachment is DesiredService.DatabaseAttachment's
// only writer, the same separation-from-ordinary-update reasoning
// UpdateServiceStorageTarget already establishes for StorageTargetID.
// att nil clears the attachment (all three columns back to ”).
// A changed attachment latches env_dirty: a running container keeps the old env.
func (db *DB) UpdateServiceDatabaseAttachment(ctx context.Context, name string, att *DatabaseAttachment) error {
	var dbName, envVar, field, instance string
	if att != nil {
		dbName, envVar, field, instance = att.DatabaseName, att.EnvVar, att.Field, att.InstanceID
		if instance == "" {
			instance = databaseInstanceOf(ctx, db, dbName)
		}
	}
	return db.updateServiceRow(ctx, "update database attachment", name, `
		UPDATE desired_services
		SET env_dirty = CASE WHEN database_attachment_name IS NOT ? OR database_attachment_env_var IS NOT ? OR database_attachment_field IS NOT ? THEN 1 ELSE env_dirty END,
			database_attachment_name = ?, database_attachment_env_var = ?, database_attachment_field = ?, database_attachment_instance = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE name = ?
	`, dbName, envVar, field, dbName, envVar, field, instance, name)
}

// SetServiceVaultEnvVar adds, replaces (ref non-nil) or removes (ref nil) one
// VaultEnv entry. The read-modify-write runs in one transaction so concurrent
// writers of other keys cannot lose each other's update.
func (db *DB) SetServiceVaultEnvVar(ctx context.Context, name, envVar string, ref *VaultEnvRef) error {
	if err := checkEnvKeys(envVar); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set vault env var for service %q: begin transaction: %w", name, err)
	}
	defer func() {
		_ = tx.Rollback() // no-op if Commit already succeeded
	}()

	var vaultEnvJSON string
	err = tx.QueryRowContext(ctx, `SELECT vault_env FROM desired_services WHERE name = ?`, name).Scan(&vaultEnvJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrServiceNotFound
	}
	if err != nil {
		return fmt.Errorf("store: set vault env var for service %q: read existing: %w", name, err)
	}

	vaultEnv := map[string]VaultEnvRef{}
	if vaultEnvJSON != "" {
		if err := json.Unmarshal([]byte(vaultEnvJSON), &vaultEnv); err != nil {
			return fmt.Errorf("store: set vault env var for service %q: decode existing: %w", name, err)
		}
	}
	if ref == nil {
		delete(vaultEnv, envVar)
	} else {
		vaultEnv[envVar] = *ref
	}

	updated, err := json.Marshal(vaultEnv)
	if err != nil {
		return fmt.Errorf("store: set vault env var for service %q: encode: %w", name, err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE desired_services SET vault_env = ?, env_dirty = 1, env_version = env_version + 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, string(updated), name); err != nil {
		return fmt.Errorf("store: set vault env var for service %q: %w", name, err)
	}
	if ref == nil {
		if err := dropVariableNotes(ctx, tx, name, envVar); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set vault env var for service %q: commit: %w", name, err)
	}
	return nil
}

// SetServiceDatabaseEnvVar adds, replaces (ref non-nil) or removes (ref nil)
// one DatabaseEnv entry, in one transaction like SetServiceVaultEnvVar.
// DatabaseAttachment keeps its own setter.
func (db *DB) SetServiceDatabaseEnvVar(ctx context.Context, name, envVar string, ref *DatabaseEnvRef) error {
	if err := checkEnvKeys(envVar); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set database env var for service %q: begin transaction: %w", name, err)
	}
	defer func() {
		_ = tx.Rollback() // no-op if Commit already succeeded
	}()

	var databaseEnvJSON string
	err = tx.QueryRowContext(ctx, `SELECT database_env FROM desired_services WHERE name = ?`, name).Scan(&databaseEnvJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrServiceNotFound
	}
	if err != nil {
		return fmt.Errorf("store: set database env var for service %q: read existing: %w", name, err)
	}

	databaseEnv := map[string]DatabaseEnvRef{}
	if databaseEnvJSON != "" {
		if err := json.Unmarshal([]byte(databaseEnvJSON), &databaseEnv); err != nil {
			return fmt.Errorf("store: set database env var for service %q: decode existing: %w", name, err)
		}
	}
	if ref == nil {
		delete(databaseEnv, envVar)
	} else {
		stamped := *ref
		if stamped.Instance == "" {
			stamped.Instance = databaseInstanceOf(ctx, tx, stamped.Database)
		}
		databaseEnv[envVar] = stamped
	}

	updated, err := json.Marshal(databaseEnv)
	if err != nil {
		return fmt.Errorf("store: set database env var for service %q: encode: %w", name, err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE desired_services SET database_env = ?, env_dirty = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, string(updated), name); err != nil {
		return fmt.Errorf("store: set database env var for service %q: %w", name, err)
	}
	if ref == nil {
		if err := dropVariableNotes(ctx, tx, name, envVar); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set database env var for service %q: commit: %w", name, err)
	}
	return nil
}

// UpdateServiceApp assigns svc to app appID, the only way
// desired_services.app_id ever changes outside migrations/0039_apps.sql's
// own backfill: SaveDesiredService's own doc comment explains why this
// is deliberately excluded from that method's full-record-replace
// semantics, the same reasoning UpdateServiceNode/UpdateServiceProject
// already establish for NodeID/ProjectID.
func (db *DB) UpdateServiceApp(ctx context.Context, name, appID string) error {
	return db.updateServiceRow(ctx, "update app", name, `
		UPDATE desired_services SET app_id = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, appID, name)
}

// UpdateServiceReplicas sets the replica count alone, for a per-node service whose
// count follows the eligible node list.
func (db *DB) UpdateServiceReplicas(ctx context.Context, name string, replicas int) error {
	return db.updateServiceRow(ctx, "update replicas", name, `
		UPDATE desired_services SET replicas = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, replicas, name)
}

// UpdateServiceReplicaNodes records the node of each replica index, or clears
// the spread when nodes is empty. It bumps the fence token when a replica
// changes node, so a late call from the old placement is refused.
func (db *DB) UpdateServiceReplicaNodes(ctx context.Context, name string, nodes []string) error {
	if nodes == nil {
		nodes = []string{}
	}
	encoded, err := json.Marshal(nodes)
	if err != nil {
		return fmt.Errorf("store: marshal replica_nodes for service %q: %w", name, err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: update replica nodes for service %q: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	var cur DesiredService
	var curJSON string
	err = tx.QueryRowContext(ctx, `SELECT node_id, replicas, replica_nodes FROM desired_services WHERE name = ?`, name).Scan(&cur.NodeID, &cur.Replicas, &curJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrServiceNotFound
	}
	if err != nil {
		return fmt.Errorf("store: update replica nodes for service %q: read: %w", name, err)
	}
	if curJSON != "" {
		if err := json.Unmarshal([]byte(curJSON), &cur.ReplicaNodes); err != nil {
			return fmt.Errorf("store: update replica nodes for service %q: decode: %w", name, err)
		}
	}
	if replicaPlacementMoved(&cur, nodes) {
		tok, err := nextFenceEpoch(ctx, tx, fenceScopeService, 0)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE desired_services SET fence_token = ? WHERE name = ?`, tok, name); err != nil {
			return fmt.Errorf("store: bump fence token after replica move of %q: %w", name, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE desired_services SET replica_nodes = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, string(encoded), name); err != nil {
		return fmt.Errorf("store: update replica nodes for service %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: update replica nodes for service %q: commit: %w", name, err)
	}
	return nil
}

// replicaPlacementMoved reports whether any replica index lands on another node than it does now.
func replicaPlacementMoved(cur *DesiredService, next []string) bool {
	at := func(nodes []string, i int) string {
		if i < len(nodes) {
			return nodes[i]
		}
		return cur.NodeID
	}
	replicas := max(cur.Replicas, DefaultReplicas)
	for i := 0; i < replicas; i++ {
		if at(cur.ReplicaNodes, i) != at(next, i) {
			return true
		}
	}
	return false
}

// MarkServicesEnvDirty latches env_dirty on the named apps after a value they
// inherit changed. It restarts nothing; rows already latched keep their rev.
func (db *DB) MarkServicesEnvDirty(ctx context.Context, names []string) error {
	if len(names) == 0 {
		return nil
	}
	list, err := json.Marshal(names)
	if err != nil {
		return fmt.Errorf("store: mark env changed: marshal: %w", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE desired_services SET env_dirty = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE env_dirty = 0 AND name IN (SELECT value FROM json_each(?))`, string(list)); err != nil {
		return fmt.Errorf("store: mark env changed: %w", err)
	}
	return nil
}

// UpdateServiceMaintenanceHold sets or clears (hold == "") the service's maintenance hold.
func (db *DB) UpdateServiceMaintenanceHold(ctx context.Context, name, hold string) error {
	res, err := db.ExecContext(ctx, `UPDATE desired_services SET maintenance_hold = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, hold, name)
	if err != nil {
		return fmt.Errorf("store: update maintenance hold for service %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update maintenance hold for service %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return fmt.Errorf("store: update maintenance hold for service %q: %w", name, ErrServiceNotFound)
	}
	return nil
}

// UpdateServiceSuspended is the only way suspended ever changes, the
// same "own single-purpose setter, excluded from SaveDesiredService"
// reasoning UpdateServiceNode/UpdateServiceProject/
// UpdateServiceStorageTarget already establish. Setting it true does
// not by itself stop any container: internal/reconcile/application's
// controller is what converges to zero containers once it observes
// Suspended on its next reconcile, the same level-triggered separation
// DeleteDesiredService's own doc comment describes for delete.
func (db *DB) UpdateServiceSuspended(ctx context.Context, name string, suspended bool) error {
	query := `UPDATE desired_services SET suspended = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`
	args := []any{suspended, name}
	pause := restorePauseOf(ctx)
	if suspended {
		if pause == "" {
			// First, so a restore that ends right now cannot start the app after this stop.
			if err := db.keepStoppedAfterRestore(ctx, name); err != nil {
				return err
			}
		}
	} else {
		// Every start ends here, so none can run on a volume that is being replaced or was left half filled.
		if !isVolumeWorkStart(ctx) {
			query += ` AND NOT (suspended = 1 AND ` + startHeldByVolumeWork + `)`
		}
		query += ` AND NOT (suspended = 1 AND ` + startHeldByRestorePause + `)`
		args = append(args, pause)
		if pause != "" {
			query += ` AND ` + restorePauseMayStart
			args = append(args, pause)
		}
	}
	if err := db.updateServiceRow(ctx, "update suspended", name, query, args...); err != nil {
		if !suspended && errors.Is(err, ErrServiceNotFound) {
			if why, herr := db.VolumeWorkStartHold(ctx, name); herr != nil || why != "" {
				return errors.Join(fmt.Errorf("%w: %s", ErrStartHeldByVolumeWork, why), herr)
			}
		}
		return err
	}
	// Any plain stop ends a nap: only SuspendServiceForNap arms one.
	if suspended {
		if err := db.dropNap(ctx, name); err != nil {
			return err
		}
	}
	if !suspended {
		// Resuming creates fresh containers, so env_dirty clears. Only a dirty row is
		// written: naming the column bumps rev, which would make every wake a new release.
		if _, err := db.ExecContext(ctx, clearEnvDirtyOnStart, name); err != nil {
			return fmt.Errorf("store: clear env dirty for %q: %w", name, err)
		}
		if err := db.EndInterruptedWork(ctx, name); err != nil {
			return err
		}
		if err := db.keepStartedAppExpiry(ctx, name); err != nil {
			return err
		}
	}
	return db.noteAppChange(ctx, name)
}

// SetServiceAutoRollbackOnCrashloop is the only way
// auto_rollback_on_crashloop ever changes, the same "own single-purpose
// setter, excluded from SaveDesiredService" reasoning UpdateServiceNode/
// UpdateServiceProject/UpdateServiceStorageTarget/UpdateServiceSuspended
// already establish.
func (db *DB) SetServiceAutoRollbackOnCrashloop(ctx context.Context, name string, enabled bool) error {
	return db.updateServiceRow(ctx, "update auto rollback on crashloop", name, `
		UPDATE desired_services SET auto_rollback_on_crashloop = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, enabled, name)
}

// SetServiceAutoRollbackOnSLOBurn is the only way
// auto_rollback_on_slo_burn ever changes, the same "own single-purpose
// setter, excluded from SaveDesiredService" reasoning
// SetServiceAutoRollbackOnCrashloop already establishes. mode must be one
// of the AutoRollbackSLOBurn* constants; the caller (handleSetAutoRollbackSLOBurn)
// validates that before calling this.
func (db *DB) SetServiceAutoRollbackOnSLOBurn(ctx context.Context, name, mode string) error {
	return db.updateServiceRow(ctx, "update auto rollback on slo burn", name, `
		UPDATE desired_services SET auto_rollback_on_slo_burn = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, mode, name)
}

// SetServiceBadgeEnabled is the only way badge_enabled ever changes, the
// same "own single-purpose setter, excluded from SaveDesiredService"
// reasoning SetServiceExecEnabled already establishes.
func (db *DB) SetServiceBadgeEnabled(ctx context.Context, name string, enabled bool) error {
	return db.updateServiceRow(ctx, "update badge enabled", name, `
		UPDATE desired_services SET badge_enabled = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, enabled, name)
}

// SetServiceExecEnabled is the only way exec_enabled ever changes, the
// same "own single-purpose setter, excluded from SaveDesiredService"
// reasoning SetServiceAutoRollbackOnCrashloop and
// UpdateServiceNode/UpdateServiceProject/UpdateServiceStorageTarget/
// UpdateServiceSuspended already establish.
func (db *DB) SetServiceExecEnabled(ctx context.Context, name string, enabled bool) error {
	return db.updateServiceRow(ctx, "update exec enabled", name, `
		UPDATE desired_services SET exec_enabled = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, enabled, name)
}

// RestartService is the only writer of restart_nonce (see SaveDesiredService).
// The value is only compared for equality, so short random hex is enough.
func (db *DB) RestartService(ctx context.Context, name string) error {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Errorf("store: restart service %q: generate nonce: %w", name, err)
	}
	nonce := hex.EncodeToString(buf)

	// Also clears env_dirty: a restart recreates the container from
	// current desired state, the same "fresh container creation" moment
	// DesiredService.EnvDirty's own doc comment says clears it. A stopped
	// app gets no container, so its changes are still not live.
	res, err := db.execGuarded(ctx, `
		UPDATE desired_services SET restart_nonce = ?, env_dirty = CASE WHEN suspended = 1 THEN env_dirty ELSE 0 END, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, nonce, name)
	if err != nil {
		return fmt.Errorf("store: restart service %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: restart service %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrServiceNotFound
	}
	return db.noteAppChange(ctx, name)
}
