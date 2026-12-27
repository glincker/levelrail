package docker

import (
	"context"
	"fmt"
	"sync"

	dockerclient "github.com/moby/moby/client"
)

// pauseHolds counts the backups of this process that keep a container paused, by container ID.
var pauseHolds = struct {
	mu sync.Mutex
	n  map[string]int
}{n: map[string]int{}}

// HoldPause marks a container as paused on purpose until release is called, so the
// reconciler leaves it alone. A restart drops every hold, and the reconciler resumes the container.
func HoldPause(id string) (release func()) {
	pauseHolds.mu.Lock()
	defer pauseHolds.mu.Unlock()
	pauseHolds.n[id]++
	return sync.OnceFunc(func() {
		pauseHolds.mu.Lock()
		defer pauseHolds.mu.Unlock()
		if pauseHolds.n[id]--; pauseHolds.n[id] <= 0 {
			delete(pauseHolds.n, id)
		}
	})
}

// PauseHeld reports whether a backup of this process holds the container paused.
func PauseHeld(id string) bool {
	pauseHolds.mu.Lock()
	defer pauseHolds.mu.Unlock()
	return pauseHolds.n[id] > 0
}

// PauseContainer freezes every process in a container (cgroup freezer) so
// its files stop changing without a restart.
func (c *Client) PauseContainer(ctx context.Context, id string) error {
	if err := c.guardExternal(ctx, id); err != nil {
		return err
	}
	if _, err := c.cli.ContainerPause(ctx, id, dockerclient.ContainerPauseOptions{}); err != nil {
		return fmt.Errorf("docker: pause container %q: %w", id, err)
	}
	return nil
}

// UnpauseContainer resumes a paused container.
func (c *Client) UnpauseContainer(ctx context.Context, id string) error {
	if err := c.guardExternal(ctx, id); err != nil {
		return err
	}
	if _, err := c.cli.ContainerUnpause(ctx, id, dockerclient.ContainerUnpauseOptions{}); err != nil {
		return fmt.Errorf("docker: unpause container %q: %w", id, err)
	}
	return nil
}

// CanPause reports whether this runtime may nap containers; Podman is left to deep sleep.
func (c *Client) CanPause(ctx context.Context) bool {
	return !c.isPodman(ctx)
}
