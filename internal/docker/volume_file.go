package docker

import (
	"context"
	"fmt"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	dockerclient "github.com/moby/moby/client"
)

// ReadVolumeFile reads one small file from a named volume through a created,
// never started helper, so the daemon reads it regardless of file owner or mode.
func (c *Client) ReadVolumeFile(ctx context.Context, volumeName, relPath string) ([]byte, error) {
	if err := c.ensureImage(ctx, chownHelperImage, nil, false, nil); err != nil {
		return nil, err
	}
	resp, err := c.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{
		Config:     &container.Config{Image: c.runRef(ctx, chownHelperImage), Labels: c.withInstanceLabel(nil)},
		HostConfig: &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: volumeName, Target: "/v", ReadOnly: true}}},
	})
	if err != nil {
		return nil, fmt.Errorf("create reader for volume %q: %w", volumeName, err)
	}
	defer func() {
		rmCtx, cancel := DetachedContext(ctx)
		defer cancel()
		_, _ = c.cli.ContainerRemove(rmCtx, resp.ID, dockerclient.ContainerRemoveOptions{Force: true})
	}()
	return c.readContainerFile(ctx, resp.ID, "/v/"+relPath)
}
