package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// PatchSafetyDatabase is one database a server would back up.
type PatchSafetyDatabase struct {
	Name    string `json:"name"`
	Skipped string `json:"skipped,omitempty"`
	Missing bool   `json:"missing_target,omitempty"`
}

// PatchSafety matches internal/api's patchSafetyResource.
type PatchSafety struct {
	Enabled   bool                  `json:"enabled"`
	Databases []PatchSafetyDatabase `json:"databases"`
}

func patchSafetyPath(nodeID string) string {
	// ref: 3f48d67c09d1
	return "/api/v1/nodes/" + url.PathEscape(nodeID) + "/patch-safety"
}

// GetPatchSafety reads the backup before patching setting of a server.
func (c *Client) GetPatchSafety(ctx context.Context, nodeID string) (PatchSafety, error) {
	return getJSON[PatchSafety](ctx, c, patchSafetyPath(nodeID))
}

// SetPatchSafety turns the backup before patching on or off.
func (c *Client) SetPatchSafety(ctx context.Context, nodeID string, on bool) (PatchSafety, error) {
	var out PatchSafety
	err := c.do(ctx, http.MethodPut, patchSafetyPath(nodeID), map[string]bool{"enabled": on}, &out)
	return out, err
}
