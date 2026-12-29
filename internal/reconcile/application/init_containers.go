package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// initLogTail is the share of a hook's output cap kept in a failure message.
const initLogTail = hookOutputCap / 16

// WithInitTimeout sets the run limit of an init container that names none.
func WithInitTimeout(d func(ctx context.Context) time.Duration) Option {
	return func(c *Controller) { c.initTimeout = d }
}

func (c *Controller) initDefaultTimeout(ctx context.Context) time.Duration {
	if c.initTimeout != nil {
		if d := c.initTimeout(ctx); d > 0 {
			return d
		}
	}
	return c.hookLimit(ctx)
}

// runInitContainers runs each init container to completion in order, before the
// app container is created or started. The first failure stops the chain and
// returns the tail of its output.
func (c *Controller) runInitContainers(ctx context.Context, desired *store.DesiredService) error {
	if c.releasedErr != nil && len(desired.InitContainers) > 0 {
		return c.releasedErr
	}
	for _, ic := range desired.InitContainers {
		d := *desired
		if ic.Image != "" {
			d.Image, d.ImageID, d.ImageIDRef = ic.Image, "", ""
		}
		timeout := c.initDefaultTimeout(ctx)
		if p, err := time.ParseDuration(ic.Timeout); err == nil && p > 0 {
			timeout = p
		}
		if err := c.runInitContainer(ctx, &d, desired.Image, ic.Name, ic.Command, ic.Env, timeout); err != nil {
			return fmt.Errorf("init container %q: %w", ic.Name, err)
		}
	}
	return nil
}

func (c *Controller) runInitContainer(ctx context.Context, desired *store.DesiredService, releaseImage, name string, command []string, env map[string]string, timeout time.Duration) error {
	defer ownTimeLimit(ctx, timeout)()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cname := InitContainerName(c.serviceName, name)
	old, err := c.runtime.InspectByName(runCtx, cname)
	if err != nil {
		return fmt.Errorf("inspect old container: %w", err)
	}
	if old != nil {
		if old.Running {
			return errors.New("previous run is still running")
		}
		if err := c.removeContainer(runCtx, old.ID); err != nil {
			return fmt.Errorf("remove old container: %w", err)
		}
	}
	built, err := c.buildJobSpec(runCtx, desired, releaseImage, cname, command, nil)
	if err != nil {
		return fmt.Errorf("build container: %w", err)
	}
	for k, v := range env {
		if built.Spec.Env == nil {
			built.Spec.Env = map[string]string{}
		}
		built.Spec.Env[k] = v
	}
	longest := 0
	for _, v := range built.SecretValues {
		longest = max(longest, len(v))
	}
	out, err := docker.RunToCompletionVia(runCtx, c.runtime, built.Spec, hookOutputCap+longest)
	tail := strings.TrimSpace(redactTail(out.Output, built.SecretValues, longest, initLogTail))
	switch {
	case err != nil:
		return withTail(errors.New(redactValues(err.Error(), built.SecretValues)), tail)
	case out.OOMKilled:
		return withTail(errors.New("killed for exceeding memory"), tail)
	case out.ExitCode != 0:
		return withTail(fmt.Errorf("exited %d", out.ExitCode), tail)
	}
	return nil
}

func withTail(err error, tail string) error {
	if tail == "" {
		return err
	}
	return fmt.Errorf("%w, last output: %s", err, tail)
}
