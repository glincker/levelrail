package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type previewScopeStore interface {
	ListPreviewEnvironments(ctx context.Context) ([]store.PreviewEnvironment, error)
	ListPreviewEphemeralDatabasesByPreview(ctx context.Context, previewEnvironmentID string) ([]store.PreviewEphemeralDatabase, error)
	GetAppByName(ctx context.Context, name string) (store.App, error)
	ListServicesByApp(ctx context.Context, appID string) ([]store.DesiredService, error)
}

// previewAlertScope is empty while alerts.include_previews is on.
func previewAlertScope(db previewScopeStore, rs *runtimesettings.Service) alerting.PreviewScopeSource {
	// ref: 2b9f14370155
	return func(ctx context.Context) (alerting.PreviewScope, error) {
		if rs != nil && rs.Bool(ctx, runtimesettings.KeyAlertsIncludePreviews) {
			return alerting.PreviewScope{}, nil
		}
		return readPreviewScope(ctx, db)
	}
}

// readPreviewScope covers pull request previews only; branch deploys can be long lived staging.
func readPreviewScope(ctx context.Context, db previewScopeStore) (alerting.PreviewScope, error) {
	scope := alerting.PreviewScope{Services: map[string]bool{}, Databases: map[string]bool{}}
	previews, err := db.ListPreviewEnvironments(ctx)
	if err != nil {
		return alerting.PreviewScope{}, fmt.Errorf("list preview environments: %w", err)
	}
	for _, p := range previews {
		dbs, err := db.ListPreviewEphemeralDatabasesByPreview(ctx, p.ID)
		if err != nil {
			return alerting.PreviewScope{}, fmt.Errorf("list preview databases: %w", err)
		}
		for _, d := range dbs {
			scope.Databases[d.DatabaseName] = true
		}
		app, err := db.GetAppByName(ctx, p.PreviewAppID)
		if errors.Is(err, store.ErrAppNotFound) {
			scope.Services[p.PreviewAppID] = true
			continue
		}
		if err != nil {
			return alerting.PreviewScope{}, fmt.Errorf("load preview app: %w", err)
		}
		if olderThanPreview(app.CreatedAt, p.CreatedAt) {
			continue // the preview cannot have created it, so it is a real app
		}
		services, err := db.ListServicesByApp(ctx, app.ID)
		if err != nil {
			return alerting.PreviewScope{}, fmt.Errorf("list preview services: %w", err)
		}
		scope.Services[p.PreviewAppID] = true
		for _, s := range services {
			scope.Services[s.Name] = true
		}
	}
	return scope, nil
}

// olderThanPreview compares whole seconds; an unreadable age counts as older so the app stays alerted.
func olderThanPreview(appCreated, previewCreated string) bool {
	a, aerr := time.Parse(time.RFC3339Nano, appCreated)
	p, perr := time.Parse(time.RFC3339Nano, previewCreated)
	if aerr != nil || perr != nil {
		return true
	}
	return a.Truncate(time.Second).Before(p.Truncate(time.Second))
}
