package apiclient

import (
	"context"
	"net/http"
)

// ComposeServiceSize is one stack service's memory, CPU and replicas; zero memory or CPU is unlimited.
type ComposeServiceSize struct {
	MemoryBytes int64 `json:"memory_bytes"`
	NanoCPUs    int64 `json:"nano_cpus"`
	Replicas    int   `json:"replicas"`
}

// ComposeOverride compares a service's file size with what is overridden.
type ComposeOverride struct {
	Service  string             `json:"service"`
	File     ComposeServiceSize `json:"file"`
	Override ComposeServiceSize `json:"override"`
	Differs  bool               `json:"differs"`
}

// ComposeOverrides is GET /api/v1/apps/{name}/compose/overrides.
type ComposeOverrides struct {
	AppID    string            `json:"app_id"`
	Services []ComposeOverride `json:"services"`
}

// ComposeOverridesFor lists every service's file and override sizes.
func (c *Client) ComposeOverridesFor(ctx context.Context, name string) (ComposeOverrides, error) {
	// ref: 9950ae672e1d
	return getJSON[ComposeOverrides](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/compose/overrides")
}

// SetComposeOverride replaces one service's override; a zero field returns to the file's value.
func (c *Client) SetComposeOverride(ctx context.Context, name, service string, size ComposeServiceSize) (ComposeOverride, error) {
	var out ComposeOverride
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/compose/services/"+PathEscape(service)+"/override", size, &out)
	return out, err
}
