package main

import (
	"context"
	"strings"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// pipelineEnvironmentProtected looks the job's environment up by name in the
// project that owns the app. A lookup error counts as not found, so the job waits.
func pipelineEnvironmentProtected(db *store.DB, settings *runtimesettings.Service) func(ctx context.Context, app, environment string) (bool, bool) {
	// ref: 3c41dab2a4d4
	return func(ctx context.Context, app, environment string) (bool, bool) {
		svc, err := db.GetDesiredService(ctx, app)
		if err != nil || svc == nil || svc.ProjectID == "" {
			return true, false
		}
		envs, err := db.ListEnvironmentsByProject(ctx, svc.ProjectID)
		if err != nil {
			return true, false
		}
		for _, e := range envs {
			if strings.EqualFold(e.Name, environment) {
				held, err := api.DeployNeedsApproval(ctx, settings, e)
				return held || err != nil, true
			}
		}
		return true, false
	}
}
