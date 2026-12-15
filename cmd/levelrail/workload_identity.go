package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/workloadid"
)

// workloadIdentityIssuer is filled once the OIDC manager exists, which happens in a later boot stage.
var workloadIdentityIssuer = &workloadid.LateIssuer{}

// identitySettings reads live settings, falling back to the stored ones before the API router has them.
type identitySettings struct {
	live     func() *runtimesettings.Service
	fallback *runtimesettings.Service
}

func (s identitySettings) svc() *runtimesettings.Service {
	// ref: a59d83a73649
	if v := s.live(); v != nil {
		return v
	}
	return s.fallback
}

func (s identitySettings) Duration(ctx context.Context, key string) time.Duration {
	return s.svc().Duration(ctx, key)
}

func (s identitySettings) String(ctx context.Context, key string) string {
	return s.svc().String(ctx, key)
}

// newWorkloadIdentity builds the token worker and starts its refresh loop.
func newWorkloadIdentity(ctx context.Context, db *store.DB, dataDir string, live func() *runtimesettings.Service, logger *slog.Logger) *workloadid.Worker {
	w := &workloadid.Worker{
		Root:     filepath.Join(dataDir, "identity"),
		Issuer:   workloadIdentityIssuer,
		Source:   db,
		Settings: identitySettings{live: live, fallback: runtimesettings.New(db, nil)},
		Logger:   logger,
	}
	go w.Run(ctx)
	return w
}
