package rollbackref

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// HolderKey identifies the holder of one app's pin.
type HolderKey struct{ App, DeployID string }

func (g *Guard) holdersOn(ctx context.Context) bool {
	// ref: 5a0b250bfb64
	return g.HoldersOn == nil || g.HoldersOn(ctx)
}

// Held lists the pins that currently have a holder.
func (g *Guard) Held(ctx context.Context) (map[HolderKey]bool, error) {
	out := map[HolderKey]bool{}
	if g.Holders == nil {
		return out, nil
	}
	list, err := g.Holders.ListImageHolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("rollbackref: %w", err)
	}
	for _, h := range list {
		out[HolderKey{h.App, h.DeployID}] = true
	}
	return out, nil
}

// SyncHolders makes the holder containers match the pins and the setting.
func (g *Guard) SyncHolders(ctx context.Context) (created, removed int, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.syncHolders(ctx)
}

func (g *Guard) syncHolders(ctx context.Context) (created, removed int, err error) {
	if g.Holders == nil {
		return 0, 0, nil
	}
	// Holders are listed before pins: a pin row is saved before its holder, so no fresh holder looks stale.
	existing, err := g.Holders.ListImageHolders(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("rollbackref: %w", err)
	}
	want := map[HolderKey]store.RollbackPin{}
	if g.holdersOn(ctx) {
		targets, err := g.targets(ctx)
		if err != nil {
			return 0, 0, err
		}
		for _, t := range targets {
			if t.pin != nil {
				want[HolderKey{t.app, t.pin.DeployAttemptID}] = *t.pin
			}
		}
	}
	var errs []error
	have := map[HolderKey]bool{}
	for _, h := range existing {
		k := HolderKey{h.App, h.DeployID}
		pin, ok := want[k]
		if ok && !have[k] && (pin.ImageID == "" || h.ImageID == "" || h.ImageID == pin.ImageID) {
			have[k] = true
			continue
		}
		if err := g.Holders.RemoveImageHolder(ctx, h.ID); err != nil {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	for k, pin := range want {
		if have[k] {
			continue
		}
		id, err := g.Images.InspectImageID(ctx, pin.PinRef)
		if err != nil || id == "" || (pin.ImageID != "" && id != pin.ImageID) {
			continue
		}
		if err := g.Holders.CreateImageHolder(ctx, docker.HolderSpec{Name: docker.HolderName(g.Namespace, k.App, k.DeployID), Image: pin.PinRef, App: k.App, DeployID: k.DeployID}); err != nil {
			errs = append(errs, err)
			continue
		}
		created++
	}
	if err := errors.Join(errs...); err != nil {
		return created, removed, fmt.Errorf("rollbackref: sync holders: %w", err)
	}
	return created, removed, nil
}

// DropApp removes every holder of a deleted app, so its images can be removed.
func (g *Guard) DropApp(ctx context.Context, app string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.Holders == nil {
		return nil
	}
	list, err := g.Holders.ListImageHolders(ctx)
	if err != nil {
		return fmt.Errorf("rollbackref: %w", err)
	}
	var errs []error
	for _, h := range list {
		if h.App != app {
			continue
		}
		if err := g.Holders.RemoveImageHolder(ctx, h.ID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
