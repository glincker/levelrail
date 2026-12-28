package apiclient

import (
	"context"
	"net/url"
	"time"
)

// KernelEvent is one host kernel fault.
type KernelEvent struct {
	Kind      string    `json:"kind"`
	At        time.Time `json:"at"`
	Count     int       `json:"count"`
	Process   string    `json:"process,omitempty"`
	Container string    `json:"container,omitempty"`
	App       string    `json:"app,omitempty"`
	Device    string    `json:"device,omitempty"`
	Message   string    `json:"message"`
}

// KernelEvents matches internal/api's kernelEventsResource.
type KernelEvents struct {
	Available bool          `json:"available"`
	Reason    string        `json:"reason,omitempty"`
	Since     time.Time     `json:"since"`
	Events    []KernelEvent `json:"events"`
}

// GetKernelEvents reads the kernel faults of a server, this server when nodeID is empty.
func (c *Client) GetKernelEvents(ctx context.Context, nodeID string) (KernelEvents, error) {
	// ref: 2bd04ef5e34e
	path := "/api/v1/system/kernel-events"
	if nodeID != "" {
		path = "/api/v1/nodes/" + url.PathEscape(nodeID) + "/kernel-events"
	}
	return getJSON[KernelEvents](ctx, c, path)
}
