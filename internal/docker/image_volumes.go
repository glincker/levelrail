package docker

import (
	"context"
	"fmt"
	"sort"

	cerrdefs "github.com/containerd/errdefs"
)

// LocalImageVolumes lists the VOLUME paths of an image already on this host.
// It never pulls: an absent image yields no paths.
func (c *Client) LocalImageVolumes(ctx context.Context, ref string) ([]string, error) {
	img, err := c.cli.ImageInspect(ctx, ref)
	if cerrdefs.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("docker: inspect image %q: %w", ref, err)
	}
	if img.Config == nil {
		return nil, nil
	}
	paths := make([]string, 0, len(img.Config.Volumes))
	for p := range img.Config.Volumes {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths, nil
}
