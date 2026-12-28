package apiclient

import (
	"context"
	"net/http"
)

// ForeignProcess is an app found outside containers on an old host.
type ForeignProcess struct {
	Name     string   `json:"name"`
	Manager  string   `json:"manager"`
	Runtime  string   `json:"runtime"`
	Command  string   `json:"command"`
	WorkDir  string   `json:"work_dir,omitempty"`
	Port     int      `json:"port,omitempty"`
	EnvNames []string `json:"env_names,omitempty"`
}

// ProcessPlan is the preview of a process scan.
type ProcessPlan struct {
	Processes []ForeignProcess `json:"processes"`
	Notes     []string         `json:"notes"`
}

// ProcessScanRequest is the SSH login of the old host.
type ProcessScanRequest struct {
	SSH           AppImportSSH `json:"ssh"`
	AllowPrivate  bool         `json:"allow_private,omitempty"`
	AllowLoopback bool         `json:"allow_loopback,omitempty"`
}

// DiscoverProcesses calls POST /api/v1/imports/processes.
func (c *Client) DiscoverProcesses(ctx context.Context, req ProcessScanRequest) (ProcessPlan, error) {
	// ref: c352d90ea1b2
	var out ProcessPlan
	err := c.do(ctx, http.MethodPost, "/api/v1/imports/processes", req, &out)
	return out, err
}
