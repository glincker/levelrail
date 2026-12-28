package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	dockerclient "github.com/moby/moby/client"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/build/buildahdriver"
	"github.com/glincker/levelrail/internal/build/kodriver"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const dockerPingTimeout = 3 * time.Second

// localBuildEngine is the control plane's own build engine: the BuildKit client by default, or the Buildah or ko driver when build.driver says so.
type localBuildEngine struct {
	driver build.Driver
	// client is set only for BuildKit, which the per app cache endpoints and the tar loader need.
	client *build.Client
}

// newLocalBuildEngine keeps the BuildKit path byte for byte unless build.driver is buildah. Only then the Podman refusal in the BuildKit client is never reached.
func newLocalBuildEngine(ctx context.Context, logger *slog.Logger, db *store.DB, docker *dockerclient.Client) (*localBuildEngine, error) {
	settings := runtimesettings.New(db, os.LookupEnv)
	selected := settings.String(ctx, api.KeyBuildDriver)
	if selected == api.BuildDriverKo {
		pingCtx, cancel := context.WithTimeout(ctx, dockerPingTimeout)
		_, pingErr := docker.Ping(pingCtx, dockerclient.PingOptions{})
		cancel()
		d, err := kodriver.New(ctx, kodriver.Config{DockerDaemon: pingErr == nil})
		if err != nil {
			return nil, fmt.Errorf("build.driver is ko but it cannot be used: %w", err)
		}
		logger.Info("build engine", slog.String("driver", kodriver.Name), slog.Bool("docker_daemon", pingErr == nil))
		return &localBuildEngine{driver: d}, nil
	}
	if selected == api.BuildDriverBuildah {
		pingCtx, cancel := context.WithTimeout(ctx, dockerPingTimeout)
		_, pingErr := docker.Ping(pingCtx, dockerclient.PingOptions{})
		cancel()
		d, err := buildahdriver.New(ctx, buildahdriver.Config{DockerDaemon: pingErr == nil})
		if err != nil {
			return nil, fmt.Errorf("build.driver is buildah but it cannot be used: %w", err)
		}
		logger.Info("build engine", slog.String("driver", buildahdriver.Name), slog.Bool("docker_daemon", pingErr == nil))
		return &localBuildEngine{driver: d}, nil
	}
	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client, err := build.NewClient(connectCtx, docker, append(buildCacheOptions(ctx, db, logger), build.WithFallbackTimeouts(fallbackTimeoutsFrom(settings)))...)
	if err != nil {
		return nil, fmt.Errorf("connect to buildkit: %w", err)
	}
	return &localBuildEngine{driver: client, client: client}, nil
}

func (e *localBuildEngine) close() error {
	if e.client == nil {
		return nil
	}
	return e.client.Close()
}

func (e *localBuildEngine) router(nodes build.NodeSource, remote build.NodeBuilder, opts ...build.RouterOption) *build.Router {
	if e.client != nil {
		return build.NewRouter(e.client, nodes, remote, opts...)
	}
	return build.NewDriverRouter(e.driver, nodes, remote, opts...)
}
