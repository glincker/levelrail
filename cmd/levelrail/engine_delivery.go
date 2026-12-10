package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"

	"github.com/glincker/levelrail/internal/rollback"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/version"
)

const (
	envEngineVersion  = "LEVELRAIL_ENGINE_VERSION"
	envEngineRegistry = "LEVELRAIL_ENGINE_REGISTRY"
)

func engineDelivery(dir, repo string) *selfupgrade.EngineDelivery {
	// ref: a686cafe0797
	registry := os.Getenv(envEngineRegistry)
	if registry == "" {
		registry = selfupgrade.DefaultEngineRegistry
	}
	return &selfupgrade.EngineDelivery{
		Dir: dir, Arch: runtime.GOARCH, Registry: registry, Version: os.Getenv(envEngineVersion),
		PinURL: func(release string) string {
			return "https://raw.githubusercontent.com/" + repo + "/" + release + "/release/engine-version.txt"
		},
		Limits: selfupgrade.LimitsFromEnv(os.Getenv),
	}
}

// ensureEngine covers upgrade paths that ran an older updater: a systemd host
// install fetches its own pinned engine at start. Images ship theirs already.
func ensureEngine(ctx context.Context, exe string, logger *slog.Logger) {
	// systemd sets INVOCATION_ID; containers and dev runs do not.
	if runtime.GOOS != "linux" || os.Getenv("INVOCATION_ID") == "" || !rollback.ValidVersion(version.Version) {
		return
	}
	b, err := loadBrand()
	if err != nil || b.RepoSlug() == "" {
		return
	}
	if err := engineDelivery(filepath.Dir(exe), b.RepoSlug()).Ensure(ctx, version.Version); err != nil {
		logger.Warn("optional decision engine not delivered, using what is installed", slog.String("error", err.Error()))
	}
}
