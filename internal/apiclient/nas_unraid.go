package apiclient

import (
	"context"
	"net/http"

	"github.com/glincker/levelrail/internal/nas/unraid"
)

const unraidPath = "/api/v1/nas/unraid"

// ConnectUnraid tests and stores a connection.
func (c *Client) ConnectUnraid(ctx context.Context, cfg unraid.Config) error {
	// ref: 0ba407ccb1d0
	return c.do(ctx, http.MethodPut, unraidPath, cfg, nil)
}

// DisconnectUnraid forgets the connection.
func (c *Client) DisconnectUnraid(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, unraidPath, nil, nil)
}

// UnraidStatus reads array, disk, parity and share state.
func (c *Client) UnraidStatus(ctx context.Context) (unraid.Status, error) {
	return getJSON[unraid.Status](ctx, c, unraidPath+"/status")
}
