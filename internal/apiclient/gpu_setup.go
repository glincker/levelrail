package apiclient

import (
	"context"
	"net/http"
)

// GPUSetupRun is the state of a toolkit install.
type GPUSetupRun struct {
	Status string `json:"status,omitempty"`
	Step   string `json:"step,omitempty"`
	Error  string `json:"error,omitempty"`
}

// GPUSetup says whether the NVIDIA container toolkit can be installed.
type GPUSetup struct {
	NodeID      string      `json:"node_id"`
	Distro      string      `json:"distro,omitempty"`
	Supported   bool        `json:"supported"`
	Reason      string      `json:"reason,omitempty"`
	Installed   bool        `json:"installed"`
	LiveRestore bool        `json:"live_restore"`
	Warning     string      `json:"warning,omitempty"`
	Steps       []string    `json:"steps"`
	Run         GPUSetupRun `json:"run"`
}

func gpuSetupPath(node string) string {
	// ref: 1554571ee4e1
	return "/api/v1/nodes/" + PathEscape(node) + "/gpu-setup"
}

// GetGPUSetup reads the plan and run state.
func (c *Client) GetGPUSetup(ctx context.Context, node string) (GPUSetup, error) {
	return getJSON[GPUSetup](ctx, c, gpuSetupPath(node))
}

// StartGPUSetup installs the toolkit in the background. The caller supplies the confirmation and the owner's proof.
func (c *Client) StartGPUSetup(ctx context.Context, node string, confirm bool, proof *StepUpProof) (GPUSetup, error) {
	var out GPUSetup
	err := c.do(ctx, http.MethodPost, gpuSetupPath(node), map[string]any{"confirm": confirm, "step_up": proof}, &out)
	return out, err
}
