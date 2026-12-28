package apiclient

import (
	"context"
	"net/http"

	"github.com/glincker/levelrail/internal/nas/truenas"
)

// TrueNASStatus is the stored connection without its key.
type TrueNASStatus struct {
	Connected   bool   `json:"connected"`
	Host        string `json:"host,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

const truenasPath = "/api/v1/nas/truenas"

// ConnectTrueNAS tests and stores a connection.
func (c *Client) ConnectTrueNAS(ctx context.Context, cfg truenas.Config) (TrueNASStatus, error) {
	// ref: a6ddd559b5f5
	var out TrueNASStatus
	err := c.do(ctx, http.MethodPut, truenasPath, cfg, &out)
	return out, err
}

// DisconnectTrueNAS forgets the connection.
func (c *Client) DisconnectTrueNAS(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, truenasPath, nil, nil)
}

// TrueNASOverview lists pools, datasets, disks and alerts.
func (c *Client) TrueNASOverview(ctx context.Context) (truenas.Overview, error) {
	return getJSON[truenas.Overview](ctx, c, truenasPath+"/overview")
}

// CreateTrueNASShare makes a dataset and shares it.
func (c *Client) CreateTrueNASShare(ctx context.Context, dataset, protocol string) (truenas.Share, error) {
	var out truenas.Share
	body := map[string]string{"dataset": dataset, "protocol": protocol, "confirm": dataset}
	err := c.do(ctx, http.MethodPost, truenasPath+"/shares", body, &out)
	return out, err
}
