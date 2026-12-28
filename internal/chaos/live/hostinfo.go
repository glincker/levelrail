package live

import (
	"context"

	dockerclient "github.com/moby/moby/client"

	"github.com/glincker/levelrail/internal/benchreport"
)

// DockerInfo asks the local daemon what it is; an unreachable daemon yields the zero value.
func DockerInfo(ctx context.Context) benchreport.Docker {
	var d benchreport.Docker
	cli, err := dockerclient.New(dockerclient.FromEnv)
	if err != nil {
		return d
	}
	defer func() { _ = cli.Close() }()
	if v, err := cli.ServerVersion(ctx, dockerclient.ServerVersionOptions{}); err == nil {
		d.Version = v.Version
	}
	if info, err := cli.Info(ctx, dockerclient.InfoOptions{}); err == nil {
		d.OS = info.Info.OperatingSystem
		d.MemBytes = info.Info.MemTotal
	}
	return d
}
