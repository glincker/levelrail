package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/registry"

	"github.com/glincker/levelrail/internal/registrypin"

	dockerclient "github.com/moby/moby/client"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// warmFallbackInterval guards the loop from a zero wait if the setting is unreadable.
const warmFallbackInterval = 6 * time.Hour

// buildWarmOption wires base image warming: the list is read live, an empty list pulls nothing.
func buildWarmOption(settings *runtimesettings.Service, registry *agent.Registry, local *dockerclient.Client) build.RouterOption {
	images := func(ctx context.Context) []string {
		return settings.List(ctx, runtimesettings.KeyBuildWarmBaseImages)
	}
	return build.WithRouterWarm(images, warmPull(registry, local))
}

// warmPull pulls on the control plane for an empty node ID and through the agent for a remote node.
func warmPull(registry *agent.Registry, local *dockerclient.Client) func(ctx context.Context, nodeID, ref string) error {
	return func(ctx context.Context, nodeID, ref string) error {
		if nodeID == "" {
			return warmLocal(ctx, local, ref)
		}
		t, err := registry.Get(nodeID)
		if err != nil {
			return err
		}
		p, ok := t.(docker.ImagePuller)
		if !ok {
			return agent.ErrImagePullUnsupported
		}
		return p.PullImage(ctx, ref, nil)
	}
}

// warmLocal pulls through the image mirror and keeps the requested name.
func warmLocal(ctx context.Context, local *dockerclient.Client, ref string) error {
	from, mirrored := registrypin.Current(ctx).Rewrite(ref)
	opts := dockerclient.ImagePullOptions{}
	if mirrored {
		host, _, _ := strings.Cut(from, "/")
		if user, password, ok := registrypin.Credential(ctx, host); ok {
			auth, err := authconfig.Encode(registry.AuthConfig{Username: user, Password: password})
			if err != nil {
				return fmt.Errorf("pull %s: encode mirror login: %w", from, err)
			}
			opts.RegistryAuth = auth
		}
	}
	rc, err := local.ImagePull(ctx, from, opts)
	if err != nil {
		return fmt.Errorf("pull %s: %w", from, err)
	}
	defer func() { _ = rc.Close() }()
	if _, err := io.Copy(io.Discard, rc); err != nil {
		return fmt.Errorf("pull %s: %w", from, err)
	}
	if !mirrored || strings.Contains(ref, "@") {
		return nil
	}
	_, err = local.ImageTag(ctx, dockerclient.ImageTagOptions{Source: from, Target: ref})
	return err
}

// runBaseWarm starts the warm loop; interval and timeout are read live each round.
func runBaseWarm(ctx context.Context, router *build.Router, settings *runtimesettings.Service) {
	interval := func(c context.Context) time.Duration {
		if d := settings.Duration(c, runtimesettings.KeyBuildWarmBaseInterval); d > 0 {
			return d
		}
		return warmFallbackInterval
	}
	timeout := func(c context.Context) time.Duration {
		return settings.Duration(c, runtimesettings.KeyBuildWarmBaseTimeout)
	}
	go router.RunBaseWarm(ctx, interval, timeout)
}
