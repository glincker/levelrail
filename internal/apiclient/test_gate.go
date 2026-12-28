package apiclient

import (
	"context"
	"net/http"
)

// TestGatePlan is the detected way to run an app's tests.
type TestGatePlan struct {
	Ecosystem string   `json:"ecosystem"`
	Image     string   `json:"image"`
	Commands  []string `json:"commands"`
	Evidence  string   `json:"evidence"`
}

// TestGatePullRequest is the opened pull request.
type TestGatePullRequest struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
}

// TestGate is /api/v1/apps/{name}/test-gate.
type TestGate struct {
	Detected      bool                 `json:"detected"`
	Plan          *TestGatePlan        `json:"plan,omitempty"`
	Reason        string               `json:"reason,omitempty"`
	Pipeline      string               `json:"pipeline_name"`
	Path          string               `json:"path,omitempty"`
	YAML          string               `json:"yaml,omitempty"`
	Digest        string               `json:"digest,omitempty"`
	Exists        bool                 `json:"pipeline_exists"`
	Gated         bool                 `json:"deploys_gated"`
	GateAvailable bool                 `json:"gate_available"`
	GateReason    string               `json:"gate_reason,omitempty"`
	CheckName     string               `json:"check_name"`
	PullRequest   *TestGatePullRequest `json:"pull_request,omitempty"`
}

// TestGateRequest applies a reviewed suggestion. Mode is store, pull_request or gate.
type TestGateRequest struct {
	Mode   string `json:"mode"`
	Gate   bool   `json:"gate"`
	Digest string `json:"digest"`
}

func testGatePath(name string) string { return "/api/v1/apps/" + PathEscape(name) + "/test-gate" }

// GetTestGate calls GET /api/v1/apps/{name}/test-gate.
func (c *Client) GetTestGate(ctx context.Context, name string) (TestGate, error) {
	// ref: d9ceb74ce340
	return getJSON[TestGate](ctx, c, testGatePath(name))
}

// ApplyTestGate calls POST /api/v1/apps/{name}/test-gate.
func (c *Client) ApplyTestGate(ctx context.Context, name string, req TestGateRequest) (TestGate, error) {
	var out TestGate
	err := c.do(ctx, http.MethodPost, testGatePath(name), req, &out)
	return out, err
}
