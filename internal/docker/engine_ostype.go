package docker

import (
	"context"
	"fmt"

	dockerclient "github.com/moby/moby/client"
)

// EngineOSType is the container OS the daemon runs: "linux", or "windows"
// when Docker Desktop is switched to Windows containers.
func (c *Client) EngineOSType(ctx context.Context) (string, error) {
	info, err := c.daemonInfo(ctx)
	if err != nil {
		return "", fmt.Errorf("docker: info: %w", err)
	}
	return info.OSType, nil
}

// DaemonArch is the CPU type the daemon runs containers on (amd64, arm64), empty when it does not answer.
func (c *Client) DaemonArch(ctx context.Context) string {
	v, err := c.cli.ServerVersion(ctx, dockerclient.ServerVersionOptions{})
	if err != nil {
		return ""
	}
	return v.Arch
}
