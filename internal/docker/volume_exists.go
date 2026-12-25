package docker

import (
	"context"
	"errors"
	"fmt"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
)

// ErrVolumeExistsUnsupported means the node runtime cannot say whether a volume exists.
var ErrVolumeExistsUnsupported = errors.New("docker: this node's runtime cannot check whether a volume exists")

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

// VolumeOwnerChecker is implemented by runtimes that can prove who created a volume.
type VolumeOwnerChecker interface {
	VolumeOwnedBy(ctx context.Context, name string, owner VolumeOwner) (bool, error)
}

// VolumeOwnedBy reports whether this instance created the volume for owner. A
// missing or unlabelled volume is not owned.
func (c *Client) VolumeOwnedBy(ctx context.Context, name string, owner VolumeOwner) (bool, error) {
	v, err := c.cli.VolumeInspect(ctx, name)
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("docker: inspect volume %q: %w", name, err)
	}
	return ownerLabelsMatch(v.Labels, c.withInstanceLabel(owner.labels())), nil
}

func ownerLabelsMatch(have, want map[string]string) bool {
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return len(want) > 0
}

func platformLabels(labels map[string]string, instanceKey string) bool {
	for k := range labels {
		if strings.HasPrefix(k, hostReservedLabelPrefix) || strings.HasPrefix(k, "levelrail.") || (instanceKey != "" && k == instanceKey) {
			return true
		}
	}
	return false
}
