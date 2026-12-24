package main

import (
	"context"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// systemEnvSource wires the LEVELRAIL_* variables to live settings and the app's public address.
func systemEnvSource(deps dynamicSourceDeps) application.SystemEnvSource {
	// ref: 271234547aee
	return application.SystemEnvSource{
		Store:  deps.db,
		AppURL: deps.appPublicURL,
		Enabled: func(ctx context.Context) bool {
			s := deps.settingsService()
			return s != nil && s.Bool(ctx, runtimesettings.KeyDeploySystemEnv)
		},
	}
}
