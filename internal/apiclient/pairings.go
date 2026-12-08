package apiclient

import (
	"context"
	"time"
)

// Pairing is a pending CLI, mobile or node code (never its secret).
type Pairing struct {
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ListPairings calls GET /api/v1/pairings.
func (c *Client) ListPairings(ctx context.Context) ([]Pairing, error) {
	// ref: 606d298a00d1
	return getJSON[[]Pairing](ctx, c, "/api/v1/pairings")
}

// RevokePairing calls DELETE /api/v1/pairings/{kind}/{id}.
func (c *Client) RevokePairing(ctx context.Context, kind, id string) error {
	return c.del(ctx, "/api/v1/pairings/"+PathEscape(kind)+"/"+PathEscape(id))
}
