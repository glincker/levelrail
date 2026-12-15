package apiclient

import (
	"context"
	"net/url"
	"strconv"
)

// HubInventoryRow mirrors one row of GET /api/v1/hubs/inventory.
type HubInventoryRow struct {
	Hub         string            `json:"hub"`
	Kind        string            `json:"kind"`
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Region      string            `json:"region"`
	State       string            `json:"state"`
	PublicIP    string            `json:"public_ip,omitempty"`
	PrivateIP   string            `json:"private_ip,omitempty"`
	Labels      map[string]string `json:"labels"`
	MonthlyCost *float64          `json:"monthly_cost,omitempty"`
	LinkedNode  *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"linked_node,omitempty"`
	LinkedApp string `json:"linked_app,omitempty"`
	URL       string `json:"url"`
}

// HubInventoryPage is the body of GET /api/v1/hubs/inventory.
type HubInventoryPage struct {
	Items   []HubInventoryRow `json:"items"`
	Total   int               `json:"total"`
	Summary struct {
		ByHub       map[string]int `json:"by_hub"`
		ByKind      map[string]int `json:"by_kind"`
		MonthlyCost *float64       `json:"monthly_cost,omitempty"`
	} `json:"summary"`
	Errors []struct {
		Hub   string `json:"hub"`
		Error string `json:"error"`
	} `json:"errors"`
}

// HubInventoryQuery holds the optional filters of the cross-hub inventory.
type HubInventoryQuery struct {
	Hub, Kind, Region, Q string
	Unlinked             bool
	Limit, Offset        int
}

// ListHubInventory calls GET /api/v1/hubs/inventory.
func (c *Client) ListHubInventory(ctx context.Context, f HubInventoryQuery) (HubInventoryPage, error) {
	// ref: 3bba44111d33
	q := url.Values{}
	for k, v := range map[string]string{"hub": f.Hub, "kind": f.Kind, "region": f.Region, "q": f.Q} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if f.Unlinked {
		q.Set("unlinked", "true")
	}
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	if f.Offset > 0 {
		q.Set("offset", strconv.Itoa(f.Offset))
	}
	return getJSON[HubInventoryPage](ctx, c, "/api/v1/hubs/inventory?"+q.Encode())
}
