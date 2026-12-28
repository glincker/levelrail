package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// RuntimePackage is one container runtime package with an update.
type RuntimePackage struct {
	Name           string `json:"name"`
	CurrentVersion string `json:"current_version,omitempty"`
	NewVersion     string `json:"new_version"`
}

// RuntimeCheck is one preflight finding.
type RuntimeCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// RuntimeUpdate matches internal/api's runtimeUpdateResource.
type RuntimeUpdate struct {
	Supported   bool             `json:"supported"`
	Reason      string           `json:"reason,omitempty"`
	Manager     string           `json:"manager,omitempty"`
	Packages    []RuntimePackage `json:"packages"`
	Checks      []RuntimeCheck   `json:"checks"`
	Blocked     bool             `json:"blocked"`
	Fingerprint string           `json:"fingerprint,omitempty"`
}

func runtimeUpdatePath(nodeID string) string {
	// ref: 597a80919466
	return "/api/v1/nodes/" + url.PathEscape(nodeID) + "/runtime-update"
}

// GetRuntimeUpdate previews a Docker Engine update.
func (c *Client) GetRuntimeUpdate(ctx context.Context, nodeID string) (RuntimeUpdate, error) {
	return getJSON[RuntimeUpdate](ctx, c, runtimeUpdatePath(nodeID))
}

// StartRuntimeUpdate starts the previewed update. confirm is "docker".
func (c *Client) StartRuntimeUpdate(ctx context.Context, nodeID, confirm, fingerprint string) error {
	return c.do(ctx, http.MethodPost, runtimeUpdatePath(nodeID),
		map[string]string{"confirm": confirm, "fingerprint": fingerprint}, nil)
}
