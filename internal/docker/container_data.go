package docker

import (
	"context"
	"fmt"
	"time"
)

// DataMount is one mount of a container. Anonymous marks a volume the engine named itself,
// because the image declares it and nothing else does.
type DataMount struct {
	Destination string
	Volume      string
	Anonymous   bool
}

// DataInfo is what a check of a container's own files needs to know about it.
type DataInfo struct {
	// Image is the reference the container was asked to run.
	Image            string
	Mounts           []DataMount
	WorkingDir       string
	Created, Started time.Time
	Running          bool
}

// ContainerDataInspector is optional, discovered by type assertion like ContainerDiffer.
type ContainerDataInspector interface {
	ContainerDataInfo(ctx context.Context, id string) (DataInfo, error)
}

var _ ContainerDataInspector = (*Client)(nil)

// ContainerDataInfo implements ContainerDataInspector.
func (c *Client) ContainerDataInfo(ctx context.Context, id string) (DataInfo, error) {
	// ref: e372da084cbf
	info, err := c.containerInspect(ctx, id)
	if err != nil {
		return DataInfo{}, fmt.Errorf("docker: inspect container %s data: %w", id, err)
	}
	var out DataInfo
	for _, m := range info.Mounts {
		out.Mounts = append(out.Mounts, DataMount{Destination: m.Destination, Volume: m.Name, Anonymous: m.Name != "" && isAnonymousVolumeName(m.Name)})
	}
	if info.Config != nil {
		out.WorkingDir = info.Config.WorkingDir
		out.Image = requestedImage(ctx, info.Config.Labels, info.Config.Image)
	}
	if info.ID == "" {
		return out, nil
	}
	if info.HostConfig != nil {
		for target := range info.HostConfig.Tmpfs {
			out.Mounts = append(out.Mounts, DataMount{Destination: target})
		}
	}
	if out.Created, err = time.Parse(time.RFC3339Nano, info.Created); err != nil {
		return DataInfo{}, fmt.Errorf("docker: read creation time of container %s: %w", id, err)
	}
	if info.State != nil {
		out.Running = info.State.Running
		// Never started reads as the zero time, which is what the caller expects.
		out.Started, _ = time.Parse(time.RFC3339Nano, info.State.StartedAt)
	}
	return out, nil
}
