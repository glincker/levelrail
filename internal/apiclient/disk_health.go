package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// DiskReading is one stored SMART snapshot.
type DiskReading struct {
	At          time.Time `json:"at"`
	Passed      *bool     `json:"passed,omitempty"`
	Reallocated *int64    `json:"reallocated,omitempty"`
	Pending     *int64    `json:"pending,omitempty"`
	MediaErrors *int64    `json:"media_errors,omitempty"`
	PercentUsed *int64    `json:"percent_used,omitempty"`
	Celsius     *int64    `json:"celsius,omitempty"`
}

// SmartDiskHistory is one disk's readings and grown counters.
type SmartDiskHistory struct {
	Disk     string        `json:"disk"`
	Rising   []string      `json:"rising"`
	SelfTest string        `json:"self_test,omitempty"`
	Readings []DiskReading `json:"readings"`
}

// DiskHealth matches internal/api's diskHealthResource.
type DiskHealth struct {
	CanTest bool               `json:"can_test"`
	Disks   []SmartDiskHistory `json:"disks"`
}

// GetNodeDiskHealth reads a server's stored disk history.
func (c *Client) GetNodeDiskHealth(ctx context.Context, nodeID string) (DiskHealth, error) {
	// ref: 5fd088f37c45
	return getJSON[DiskHealth](ctx, c, "/api/v1/nodes/"+url.PathEscape(nodeID)+"/disk-health")
}

// StartDiskSelfTest starts a short or long self-test on a disk.
func (c *Client) StartDiskSelfTest(ctx context.Context, nodeID, disk, kind string) error {
	path := "/api/v1/nodes/" + url.PathEscape(nodeID) + "/disk-health/" + url.PathEscape(disk) + "/self-test"
	return c.do(ctx, http.MethodPost, path, map[string]string{"kind": kind}, nil)
}
