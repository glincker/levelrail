package apiclient

import (
	"context"
	"net/http"
	"time"
)

// ScanException is one per-app CVE exception on the scan gate.
type ScanException struct {
	ID        string    `json:"id"`
	VulnID    string    `json:"vuln_id"`
	Owner     string    `json:"owner"`
	Reason    string    `json:"reason"`
	ExpiresAt time.Time `json:"expires_at"`
	Expired   bool      `json:"expired"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by,omitempty"`
}

// ScanExceptionList is GET .../supply-chain/exceptions' body; MaxDays is the server's expiry cap.
type ScanExceptionList struct {
	Exceptions []ScanException `json:"exceptions"`
	MaxDays    int             `json:"max_days"`
}

// ScanExceptionRequest is POST .../supply-chain/exceptions' body.
type ScanExceptionRequest struct {
	VulnID    string    `json:"vuln_id"`
	Owner     string    `json:"owner"`
	Reason    string    `json:"reason"`
	ExpiresAt time.Time `json:"expires_at"`
}

func scanExceptionsPath(name string) string { return supplyChainPath(name) + "/exceptions" }

// ListScanExceptions calls GET /api/v1/apps/{name}/supply-chain/exceptions.
func (c *Client) ListScanExceptions(ctx context.Context, name string) (ScanExceptionList, error) {
	return getJSON[ScanExceptionList](ctx, c, scanExceptionsPath(name))
}

// CreateScanException calls POST /api/v1/apps/{name}/supply-chain/exceptions.
func (c *Client) CreateScanException(ctx context.Context, name string, req ScanExceptionRequest) (ScanException, error) {
	var out ScanException
	err := c.do(ctx, http.MethodPost, scanExceptionsPath(name), req, &out)
	return out, err
}

// DeleteScanException calls DELETE /api/v1/apps/{name}/supply-chain/exceptions/{id}.
func (c *Client) DeleteScanException(ctx context.Context, name, id string) error {
	return c.del(ctx, scanExceptionsPath(name)+"/"+PathEscape(id))
}
