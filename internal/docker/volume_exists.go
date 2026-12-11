package docker

import (
	"context"
	"fmt"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
)

// VolumeExists reports whether a named volume exists, whatever instance label
// it carries. ListNamedVolumes hides volumes owned by another instance, so a
// guard that must not mistake those for missing asks here instead.
func (c *Client) VolumeExists(ctx context.Context, name string) (bool, error) {
	if _, err := c.cli.VolumeInspect(ctx, name); err != nil {
		if cerrdefs.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("docker: inspect volume %q: %w", name, err)
	}
	return true, nil
}

// VolumeOwnedByPlatform reports whether a volume carries this platform's owner
// or instance labels. A missing volume is not owned.
func (c *Client) VolumeOwnedByPlatform(ctx context.Context, name string) (bool, error) {
	v, err := c.cli.VolumeInspect(ctx, name)
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("docker: inspect volume %q: %w", name, err)
	}
	return platformLabels(v.Labels, c.instanceLabelKey), nil
}

func platformLabels(labels map[string]string, instanceKey string) bool {
	for k := range labels {
		if strings.HasPrefix(k, hostReservedLabelPrefix) || strings.HasPrefix(k, "levelrail.") || (instanceKey != "" && k == instanceKey) {
			return true
		}
	}
	return false
}
