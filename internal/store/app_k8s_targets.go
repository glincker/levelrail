package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrAppK8sTargetNotFound is returned when an app has no cluster target.
var ErrAppK8sTargetNotFound = errors.New("store: app has no kubernetes target")

// AppK8sTarget says which cluster and namespace an app deploys to.
type AppK8sTarget struct {
	App       string
	Cluster   string
	Namespace string
}

// SetAppK8sTarget records or replaces an app's cluster target.
func (db *DB) SetAppK8sTarget(ctx context.Context, t AppK8sTarget) error {
	_, err := db.ExecContext(ctx, `INSERT INTO app_k8s_targets (app, cluster_name, namespace, created_at) VALUES (?, ?, ?, ?)
ON CONFLICT(app) DO UPDATE SET cluster_name = excluded.cluster_name, namespace = excluded.namespace`,
		t.App, t.Cluster, t.Namespace, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: set app k8s target: %w", err)
	}
	return nil
}

// GetAppK8sTarget returns an app's target or ErrAppK8sTargetNotFound.
func (db *DB) GetAppK8sTarget(ctx context.Context, app string) (AppK8sTarget, error) {
	t := AppK8sTarget{App: app}
	err := db.reader().QueryRowContext(ctx, `SELECT cluster_name, namespace FROM app_k8s_targets WHERE app = ?`, app).Scan(&t.Cluster, &t.Namespace)
	if errors.Is(err, sql.ErrNoRows) {
		return AppK8sTarget{}, ErrAppK8sTargetNotFound
	}
	if err != nil {
		return AppK8sTarget{}, fmt.Errorf("store: get app k8s target: %w", err)
	}
	return t, nil
}

// ListAppK8sTargets returns every target keyed by app name, for the apps list.
func (db *DB) ListAppK8sTargets(ctx context.Context) (map[string]AppK8sTarget, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT app, cluster_name, namespace FROM app_k8s_targets`)
	if err != nil {
		return nil, fmt.Errorf("store: list app k8s targets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]AppK8sTarget{}
	for rows.Next() {
		var t AppK8sTarget
		if err := rows.Scan(&t.App, &t.Cluster, &t.Namespace); err != nil {
			return nil, fmt.Errorf("store: scan app k8s target: %w", err)
		}
		out[t.App] = t
	}
	return out, rows.Err()
}

// DeleteAppK8sTarget drops an app's target when the app is removed.
func (db *DB) DeleteAppK8sTarget(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_k8s_targets WHERE app = ?`, app); err != nil {
		return fmt.Errorf("store: delete app k8s target: %w", err)
	}
	return nil
}
