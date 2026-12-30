package databackup

import (
	"context"
	"errors"
	"fmt"
)

// TarCommand streams one volume with owners and modes kept.
func TarCommand(v Volume) []string {
	// ref: aa542add8b64
	return []string{"tar", "--numeric-owner", "--xattrs", "-C", v.Mountpoint, "-cf", "-", "."}
}

// Plan is one copy. Pause and Resume stop and start the control plane, which would otherwise
// restart the containers in the middle of the copy.
type Plan struct {
	Run    Runner
	Pause  func(context.Context) error
	Resume func(context.Context) error
	// Store writes one volume into the archive.
	Store   func(context.Context, Volume) error
	Options Options
}

// Copy stops apps, then databases, stores every volume and starts them again in the opposite
// order. The restart also runs after an error or a cancelled ctx.
func (p Plan) Copy(ctx context.Context, inv Inventory) (err error) {
	var stopped []string
	defer func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.Options.RestartTimeout)
		defer cancel()
		for i := len(stopped) - 1; i >= 0; i-- {
			if _, serr := p.Run(rctx, "docker", "start", stopped[i]); serr != nil {
				err = errors.Join(err, fmt.Errorf("start %s again: %w", stopped[i], serr))
			}
		}
		if rerr := p.Resume(rctx); rerr != nil {
			err = errors.Join(err, fmt.Errorf("start the server again: %w", rerr))
		}
	}()
	if err := p.Pause(ctx); err != nil {
		return fmt.Errorf("stop the server: %w", err)
	}
	for _, databases := range []bool{false, true} {
		for _, c := range inv.Containers {
			if !c.Running || c.Database != databases {
				continue
			}
			// Recorded before the call: a cut off stop may still have stopped it.
			stopped = append(stopped, c.Name)
			if _, err := p.Run(ctx, "docker", "stop", c.Name); err != nil {
				return fmt.Errorf("stop %s: %w", c.Name, err)
			}
		}
	}
	for _, v := range inv.Volumes {
		if err := p.Store(ctx, v); err != nil {
			return fmt.Errorf("copy volume %s: %w", v.Name, err)
		}
	}
	return ctx.Err()
}
