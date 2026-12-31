package docker

import (
	"context"
	"fmt"
	"strconv"

	"github.com/moby/moby/api/types/mount"

	"github.com/glincker/levelrail/internal/lazyre"
)

// anonymousVolumeName is the random name Docker gives a volume nobody named.
var anonymousVolumeName = lazyre.New(`^[0-9a-f]{64}$`)

// LogRotationInfo is the log driver setup a container was created with.
type LogRotationInfo struct {
	Driver  string
	MaxSize string
	MaxFile int
	// AnonymousVolume marks unnamed volume data that a recreated container would not get back.
	AnonymousVolume bool
}

// LogRotationInspector is an optional Runtime capability (type-asserted) read by the doctor.
type LogRotationInspector interface {
	InspectLogRotation(ctx context.Context, id string) (LogRotationInfo, error)
}

// InspectLogRotation implements LogRotationInspector with one container inspect.
func (c *Client) InspectLogRotation(ctx context.Context, id string) (LogRotationInfo, error) {
	resp, err := c.containerInspect(ctx, id)
	if err != nil {
		return LogRotationInfo{}, fmt.Errorf("docker: inspect container %q: %w", id, err)
	}
	var out LogRotationInfo
	for _, m := range resp.Mounts {
		out.AnonymousVolume = out.AnonymousVolume || (m.Type == mount.TypeVolume && anonymousVolumeName.MatchString(m.Name))
	}
	if resp.HostConfig == nil {
		return out, nil
	}
	lc := resp.HostConfig.LogConfig
	n, _ := strconv.Atoi(lc.Config["max-file"])
	out.Driver, out.MaxSize, out.MaxFile = lc.Type, lc.Config["max-size"], n
	return out, nil
}
