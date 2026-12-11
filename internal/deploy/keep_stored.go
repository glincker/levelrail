package deploy

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// keepStored restores stored fields that d would otherwise wipe on save: a
// spec has no entrypoint, and a spec rebuilt from a stored app drops more.
func (p *Pipeline) keepStored(ctx context.Context, req Request, d *store.DesiredService) error {
	// ref: ea0b2e407beb
	cur := req.Stored
	// A preview copies the production row, never its own earlier one.
	if g, ok := p.store.(interface {
		GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	}); ok && !req.Preview {
		row, err := g.GetDesiredService(ctx, d.Name)
		switch {
		case err == nil:
			cur = row
		case !errors.Is(err, store.ErrServiceNotFound):
			return fmt.Errorf("read stored app: %w", err)
		}
	}
	if cur == nil {
		return nil
	}
	rebuild := req.Stored != nil
	// Another image must not inherit the entrypoint written for the old one.
	sameApp := (rebuild && req.Service.Build.Type != spec.BuildImage) || sameImageRepo(cur.Image, d.Image)
	if sameApp && len(d.Entrypoint) == 0 {
		d.Entrypoint = cur.Entrypoint
	}
	d.PullPolicy = cur.PullPolicy
	d.Health = store.KeepComposeHealth(d.Health, cur.Health)
	if !rebuild {
		for _, name := range cur.DependsOnHealthy {
			if slices.Contains(d.DependsOn, name) {
				d.DependsOnHealthy = append(d.DependsOnHealthy, name)
			}
		}
		return nil
	}
	if sameApp {
		d.Command, d.User, d.WorkingDir = cur.Command, cur.User, cur.WorkingDir
		d.RegistryCredentialID = cur.RegistryCredentialID
	}
	// A preview must not share production's data, ports or sizing.
	if req.Preview {
		return nil
	}
	if docker.ImageIdentityMatches(cur.Image, d.Image) {
		d.GrantedCaps = cur.GrantedCaps
	}
	d.HostPort, d.BindAddress, d.PublishedPorts = cur.HostPort, cur.BindAddress, cur.PublishedPorts
	d.Volumes, d.BindMounts = cur.Volumes, cur.BindMounts
	d.Strategy, d.Hooks = cur.Strategy, cur.Hooks
	d.Resources, d.Health, d.Runtime = cur.Resources, cur.Health, cur.Runtime
	d.DependsOn, d.DependsOnHealthy = cur.DependsOn, cur.DependsOnHealthy
	d.Workload, d.PerNodeDrain = cur.Workload, cur.PerNodeDrain
	d.InitContainers, d.Sidecars = cur.InitContainers, cur.Sidecars
	return nil
}

func sameImageRepo(a, b string) bool {
	x, xerr := reference.ParseNormalizedNamed(a)
	y, yerr := reference.ParseNormalizedNamed(b)
	return xerr == nil && yerr == nil && x.Name() == y.Name()
}
