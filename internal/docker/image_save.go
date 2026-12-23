package docker

import (
	"context"
	"fmt"
	"io"
)

// SourceImageLabel carries the control plane's image ID on a container whose node stores the same
// image under another ID. The prefix is reserved, so an operator label cannot set it.
const SourceImageLabel = "platform-reserved.source-image"

// SaveImage streams ref as a `docker save` archive. The caller closes it.
func (c *Client) SaveImage(ctx context.Context, ref string) (io.ReadCloser, error) {
	rc, err := c.cli.ImageSave(ctx, []string{ref})
	if err != nil {
		return nil, fmt.Errorf("docker: save image %q: %w", ref, err)
	}
	return rc, nil
}
