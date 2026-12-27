package docker

import (
	"context"
	"fmt"

	dockerclient "github.com/moby/moby/client"
)

// ImageArchs lists the CPU types ref has a linux build for, from its registry manifest. No layers
// are pulled. An empty list means the manifest did not say.
func (c *Client) ImageArchs(ctx context.Context, ref string) ([]string, error) {
	// ref: 1515c56495e8
	info, err := c.cli.DistributionInspect(ctx, ref, dockerclient.DistributionInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("docker: read platforms of image %q: %w", ref, err)
	}
	var out []string
	for _, p := range info.Platforms {
		// Build attestations are listed as unknown/unknown.
		if p.OS == "linux" && p.Architecture != "" && p.Architecture != "unknown" {
			out = append(out, NormalizeArch(p.Architecture))
		}
	}
	return out, nil
}
