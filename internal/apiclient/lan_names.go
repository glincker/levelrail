package apiclient

import (
	"context"
	"net/http"
	"time"
)

const lanNamesPath = "/api/v1/settings/lan-names"

// LANNameHeld binds a .local name to the app it was shown with.
type LANNameHeld struct {
	Name string `json:"name"`
	App  string `json:"app"`
}

// LANName is one .local name and what it does on the network.
type LANName struct {
	LANNameHeld
	State  string `json:"state"`
	Holder string `json:"holder,omitempty"`
	URL    string `json:"url"`
}

// LANNameNetwork is one private network of the server.
type LANNameNetwork struct {
	Interface string `json:"interface"`
	Address   string `json:"address"`
	Subnet    string `json:"subnet"`
	Error     string `json:"error,omitempty"`
}

// LANNamesStatus mirrors GET /api/v1/settings/lan-names. Candidates are apps without a name yet,
// Guarded those that cannot get one because another domain of theirs has an access rule.
type LANNamesStatus struct {
	Enabled    bool             `json:"enabled"`
	NewApps    bool             `json:"new_apps"`
	ChangedBy  string           `json:"changed_by,omitempty"`
	ChangedAt  time.Time        `json:"changed_at,omitzero"`
	Networks   []LANNameNetwork `json:"networks"`
	Names      []LANName        `json:"names"`
	Candidates []LANNameHeld    `json:"candidates"`
	Guarded    []LANNameHeld    `json:"guarded"`
}

// LANNamesChange is the update body; nil fields stay as they are.
type LANNamesChange struct {
	Enabled *bool `json:"enabled,omitempty"`
	NewApps *bool `json:"new_apps,omitempty"`
}

// GetLANNames calls GET /api/v1/settings/lan-names.
func (c *Client) GetLANNames(ctx context.Context) (LANNamesStatus, error) {
	// ref: c2af0b158fad
	return getJSON[LANNamesStatus](ctx, c, lanNamesPath)
}

// UpdateLANNames calls PATCH /api/v1/settings/lan-names.
func (c *Client) UpdateLANNames(ctx context.Context, req LANNamesChange) (LANNamesStatus, error) {
	var out LANNamesStatus
	err := c.do(ctx, http.MethodPatch, lanNamesPath, req, &out)
	return out, err
}

// ApproveLANNames calls POST /api/v1/settings/lan-names/approve.
func (c *Client) ApproveLANNames(ctx context.Context, names []LANNameHeld) (LANNamesStatus, error) {
	var out LANNamesStatus
	err := c.do(ctx, http.MethodPost, lanNamesPath+"/approve", struct {
		Names []LANNameHeld `json:"names"`
	}{names}, &out)
	return out, err
}
