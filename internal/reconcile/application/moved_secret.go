package application

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/glincker/levelrail/internal/store"
)

// withoutMovedSecret returns desired without key when the app no longer declares it, and nil when a
// declared secret simply has no value. Each call drops one key, so resolving again always ends.
// A start on released settings never asks: their names differ from the saved ones on purpose.
func (c *Controller) withoutMovedSecret(ctx context.Context, desired *store.DesiredService, key string) (*store.DesiredService, error) {
	// ref: eb7ee240d7c1
	if releasedViewOf(ctx) != nil {
		return nil, nil
	}
	named := func(ref store.SecretEnvRef) bool { return ref.Name == key }
	now, err := c.store.GetDesiredService(ctx, c.serviceName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read service again for secret %q: %w", key, err)
	}
	if now == nil || slices.ContainsFunc(now.SecretEnv, named) {
		return nil, nil
	}
	next := *desired
	next.SecretEnv = slices.DeleteFunc(slices.Clone(desired.SecretEnv), named)
	if sc := releasedScopeOf(ctx); sc != nil && sc.capture != nil {
		// The copy taken of this start must not list the key as an own secret without a value.
		sc.capture.SecretEnv = slices.DeleteFunc(slices.Clone(sc.capture.SecretEnv), named)
		sc.capture.Unset = slices.DeleteFunc(sc.capture.Unset, func(slot string) bool { return slot == key })
	}
	return &next, nil
}
