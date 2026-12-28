package apiclient

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/glincker/levelrail/internal/receiptsig"
)

// GetDeployReceipt returns one deploy's receipt decoded.
func (c *Client) GetDeployReceipt(ctx context.Context, name, deployID string) (receiptsig.Receipt, error) {
	var r receiptsig.Receipt
	data, err := c.DownloadDeployReceipt(ctx, name, deployID, "json")
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return r, fmt.Errorf("apiclient: decode deploy receipt: %w", err)
	}
	return r, nil
}

// DownloadDeployReceipt returns one deploy's receipt as raw bytes; format is "json" or "md".
func (c *Client) DownloadDeployReceipt(ctx context.Context, name, deployID, format string) ([]byte, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/deployments/" + PathEscape(deployID) + "/receipt"
	if format != "" {
		path += "?format=" + format
	}
	return c.downloadRaw(ctx, path)
}
