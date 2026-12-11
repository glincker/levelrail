package main

import (
	"context"
	"fmt"
	"os"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/objectstorage"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func newObjectStorageController(db *store.DB, mgr *secrets.Manager, runtime docker.Runtime, prefix string) *objectstorage.Controller {
	// ref: 0f065bd8812d
	// A nil *Manager must stay a nil interface.
	var sec objectstorage.Secrets
	if mgr != nil {
		sec = mgr
	}
	return objectstorage.New(db, sec, runtime,
		objectstorage.WithContainerPrefix(prefix),
		objectstorage.WithImage(os.Getenv("APP_OBJECTS_IMAGE")),
		objectstorage.WithHostPort(envIntOr("APP_OBJECTS_HOST_PORT", objectstorage.DefaultHostPort)),
		objectstorage.WithMemoryLimit(int64(envIntOr("APP_OBJECTS_MEM_LIMIT_MB", 0))<<20),
		objectstorage.WithAppNetwork(func(ctx context.Context, appName string) (string, error) {
			svc, err := db.GetDesiredService(ctx, appName)
			if err != nil {
				return "", fmt.Errorf("get app %q: %w", appName, err)
			}
			if svc.AppID == "" {
				return "", nil
			}
			return application.NetworkName(prefix, svc.AppID), nil
		}))
}
