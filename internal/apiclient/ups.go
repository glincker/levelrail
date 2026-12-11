package apiclient

import (
	"context"
	"net/http"
	"time"
)

// UPSStatus matches internal/api's upsStatusResource.
type UPSStatus struct {
	Phase          string     `json:"phase"`
	Status         string     `json:"status,omitempty"`
	ChargePercent  *int       `json:"charge_percent,omitempty"`
	RuntimeSeconds *int64     `json:"runtime_seconds,omitempty"`
	Model          string     `json:"model,omitempty"`
	Error          string     `json:"error,omitempty"`
	ReadAt         *time.Time `json:"read_at,omitempty"`
	Stopped        []string   `json:"stopped"`
	HasPassword    bool       `json:"has_password"`
}

const upsPath = "/api/v1/system/ups"

// GetUPS reads the last UPS reading and what is held stopped.
func (c *Client) GetUPS(ctx context.Context) (UPSStatus, error) {
	// ref: ac9b7876e419
	return getJSON[UPSStatus](ctx, c, upsPath)
}

// SetUPSPassword stores the NUT password.
func (c *Client) SetUPSPassword(ctx context.Context, password string) error {
	return c.do(ctx, http.MethodPut, upsPath+"/password", map[string]any{"password": password}, nil)
}

// RestoreUPS starts everything an ordered stop is still holding.
func (c *Client) RestoreUPS(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, upsPath+"/restore", nil, nil)
}
