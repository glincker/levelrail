package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// NodeTransfer matches internal/api's transferResource.
type NodeTransfer struct {
	NodeID        string     `json:"node_id"`
	Tracked       bool       `json:"tracked"`
	Since         *time.Time `json:"since,omitempty"`
	PeriodStart   time.Time  `json:"period_start"`
	PeriodEnd     time.Time  `json:"period_end"`
	ReceivedBytes int64      `json:"received_bytes"`
	SentBytes     int64      `json:"sent_bytes"`
	UsedBytes     int64      `json:"used_bytes"`
	ForecastBytes *int64     `json:"forecast_bytes,omitempty"`
	AllowanceGB   int64      `json:"allowance_gb"`
	BillingDay    int        `json:"billing_day"`
	Direction     string     `json:"direction"`
	Warn          bool       `json:"warn"`
}

// NodeTransferPlan sets a server's allowance.
type NodeTransferPlan struct {
	AllowanceGB int64  `json:"allowance_gb"`
	BillingDay  int    `json:"billing_day"`
	Direction   string `json:"direction"`
}

func nodeTransferPath(nodeID string) string {
	// ref: e5eab8925f00
	return "/api/v1/nodes/" + url.PathEscape(nodeID) + "/transfer"
}

// GetNodeTransfer reads the current billing period.
func (c *Client) GetNodeTransfer(ctx context.Context, nodeID string) (NodeTransfer, error) {
	return getJSON[NodeTransfer](ctx, c, nodeTransferPath(nodeID))
}

// SetNodeTransfer stores the allowance; 0 GB removes it.
func (c *Client) SetNodeTransfer(ctx context.Context, nodeID string, plan NodeTransferPlan) (NodeTransfer, error) {
	var out NodeTransfer
	err := c.do(ctx, http.MethodPut, nodeTransferPath(nodeID), plan, &out)
	return out, err
}
