package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// NodeProfileChange is one value a profile copy would move.
type NodeProfileChange struct {
	Section string `json:"section"`
	Name    string `json:"name"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Skipped string `json:"skipped,omitempty"`
}

// NodeProfileTarget is one server's part of a profile copy.
type NodeProfileTarget struct {
	NodeID  string              `json:"node_id"`
	Name    string              `json:"name"`
	Changes []NodeProfileChange `json:"changes"`
	Applied bool                `json:"applied,omitempty"`
	Error   string              `json:"error,omitempty"`
}

// NodeProfileResult matches internal/api's nodeProfileResult.
type NodeProfileResult struct {
	Fingerprint string              `json:"fingerprint"`
	Targets     []NodeProfileTarget `json:"targets"`
}

// CopyNodeProfile previews copying a server's settings, or applies it when fingerprint is set.
func (c *Client) CopyNodeProfile(ctx context.Context, sourceID string, targets, sections []string, fingerprint string) (NodeProfileResult, error) {
	// ref: 9098791ab2a3
	action := "/profile/preview"
	if fingerprint != "" {
		action = "/profile/apply"
	}
	var out NodeProfileResult
	err := c.do(ctx, http.MethodPost, "/api/v1/nodes/"+url.PathEscape(sourceID)+action,
		map[string]any{"targets": targets, "sections": sections, "fingerprint": fingerprint}, &out)
	return out, err
}
