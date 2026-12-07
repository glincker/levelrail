package apiclient

import "context"

// DownloadDiagnosticsBundle calls GET /api/v1/system/diagnostics-bundle and returns the redacted zip the control plane built.
func (c *Client) DownloadDiagnosticsBundle(ctx context.Context) ([]byte, error) {
	// ref: e29140f2d3b6
	return c.downloadRaw(ctx, "/api/v1/system/diagnostics-bundle")
}
