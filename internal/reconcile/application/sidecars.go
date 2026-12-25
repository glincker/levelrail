package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// sidecarSep names a sidecar "<app container>-sc-<name>". The shape never
// matches ownsContainer, so stale-container cleanup leaves sidecars alone.
const sidecarSep = "-sc-"

func sidecarName(target, name string) string { return target + sidecarSep + name }

// startSidecars brings each sidecar of target up, in spec order, before the
// app container starts. recreate replaces a running one, so a restarted app
// gets fresh companions.
func (c *Controller) startSidecars(ctx context.Context, target string, desired *store.DesiredService, recreate bool) error {
	// ref: 995a7357af38
	for _, sc := range desired.Sidecars {
		cname := sidecarName(target, sc.Name)
		old, err := c.inspectByName(ctx, cname)
		if err != nil {
			return fmt.Errorf("sidecar %q: inspect: %w", sc.Name, err)
		}
		if c.releasedErr != nil {
			// It cannot be created again, so an existing one is kept and only started.
			if old == nil {
				return fmt.Errorf("sidecar %q: %w", sc.Name, c.releasedErr)
			}
			if !old.Running {
				if err := c.startContainer(ctx, old.ID); err != nil {
					return fmt.Errorf("sidecar %q: start: %w", sc.Name, err)
				}
			}
			continue
		}
		if old != nil {
			if old.Running && !recreate {
				continue
			}
			if err := c.removeContainers(ctx, []docker.ContainerState{*old}); err != nil {
				return fmt.Errorf("sidecar %q: replace old container: %w", sc.Name, err)
			}
		}
		d := *desired
		d.Image, d.ImageID, d.ImageIDRef = sc.Image, "", ""
		built, err := c.buildContainerSpec(ctx, &d, cname, sc.Command, nil)
		if err != nil {
			return fmt.Errorf("sidecar %q: build container: %w", sc.Name, err)
		}
		for k, v := range sc.Env {
			if built.Spec.Env == nil {
				built.Spec.Env = map[string]string{}
			}
			built.Spec.Env[k] = v
		}
		id, err := c.createContainer(ctx, built.Spec)
		if err != nil {
			return fmt.Errorf("sidecar %q: create: %w", sc.Name, redactErr(err, built.SecretValues))
		}
		if err := c.startContainer(ctx, id); err != nil {
			return fmt.Errorf("sidecar %q: start: %w", sc.Name, redactErr(err, built.SecretValues))
		}
	}
	return nil
}

func redactErr(err error, secrets []string) error {
	return fmt.Errorf("%s", redactValues(err.Error(), secrets))
}

// ensureSidecars restarts a sidecar that died while its app container runs.
func (c *Controller) ensureSidecars(ctx context.Context, targets []string, desired *store.DesiredService) error {
	if len(desired.Sidecars) == 0 {
		return nil
	}
	for _, target := range targets {
		if err := c.startSidecars(ctx, target, desired, false); err != nil {
			return err
		}
	}
	return nil
}

// removeSidecarsOf removes the sidecars of an app container after it is gone,
// so they stop last. A no-op for a service that declares none.
func (c *Controller) removeSidecarsOf(ctx context.Context, container string) error {
	if !c.sidecarsOn || strings.Contains(container, sidecarSep) {
		return nil
	}
	all, err := c.listPrefix(ctx, container+sidecarSep)
	if err != nil {
		return fmt.Errorf("list sidecars of %s: %w", container, err)
	}
	return c.removeContainers(ctx, withNamePrefix(all, container+sidecarSep))
}

// removeAllSidecars removes every sidecar of this service, for a delete.
func (c *Controller) removeAllSidecars(ctx context.Context) error {
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return fmt.Errorf("list containers for %s: %w", c.serviceName, err)
	}
	var out []docker.ContainerState
	for _, cs := range all {
		target, _, ok := strings.Cut(cs.Name, sidecarSep)
		if ok && ownsContainer(c.serviceName, target) && c.ownsInstance(cs) {
			out = append(out, cs)
		}
	}
	return c.removeContainers(ctx, out)
}
