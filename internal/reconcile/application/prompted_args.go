package application

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/compose/promptarg"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
)

// fillPromptedArgs swaps saved-template placeholders in the argv for their
// sealed values only here, at container create, so desired state and API reads
// keep the placeholder. The running container's argv holds the value, as any
// command argument does.
func (c *Controller) fillPromptedArgs(ctx context.Context, spec *docker.ContainerSpec) error {
	// ref: 34a220996c8b
	has := false
	for _, e := range append(append([]string(nil), spec.Command...), spec.Entrypoint...) {
		if promptarg.Has(e) {
			has = true
			break
		}
	}
	if !has {
		return nil
	}
	if c.secretResolver == nil {
		return fmt.Errorf("service declares prompted command values but no secret resolver is configured")
	}
	if err := c.refuseReservedSecretOwner(); err != nil {
		return err
	}
	lookup := func(key string) (string, bool, error) {
		sk := promptarg.SecretKey(key)
		ok, err := c.secretResolver.Exists(ctx, c.serviceName, sk)
		if err != nil || !ok {
			return "", false, err
		}
		v, err := c.secretResolver.Resolve(ctx, c.serviceName, sk)
		if err != nil {
			return "", false, err
		}
		secretmask.Label(secretmask.RefNamespace(c.serviceName), sk, v)
		return v, true, nil
	}
	fill := func(in []string) ([]string, error) {
		out := make([]string, len(in))
		for i, e := range in {
			v, err := promptarg.Substitute(e, lookup)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	}
	var err error
	if spec.Command, err = fill(spec.Command); err != nil {
		return fmt.Errorf("fill command: %w", err)
	}
	if spec.Entrypoint, err = fill(spec.Entrypoint); err != nil {
		return fmt.Errorf("fill entrypoint: %w", err)
	}
	return nil
}
