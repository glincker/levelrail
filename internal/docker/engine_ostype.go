package docker

import (
	"context"
	"fmt"
)

// EngineOSType is the container OS the daemon runs: "linux", or "windows"
// when Docker Desktop is switched to Windows containers.
func (c *Client) EngineOSType(ctx context.Context) (string, error) {
	info, err := c.cli.Info(ctx)
	if err != nil {
		return "", fmt.Errorf("docker: info: %w", err)
	}
	return info.OSType, nil
}
