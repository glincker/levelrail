package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// VulnFixDiffLine is one line of a manifest preview.
type VulnFixDiffLine struct {
	Op   string `json:"op"`
	Text string `json:"text"`
	Line int    `json:"line"`
}

// VulnFix is one direct dependency bump.
type VulnFix struct {
	Ecosystem       string            `json:"ecosystem"`
	Package         string            `json:"package"`
	From            string            `json:"from"`
	To              string            `json:"to"`
	Major           bool              `json:"major_change"`
	Vulnerabilities []string          `json:"vulnerabilities"`
	Severity        string            `json:"severity"`
	Path            string            `json:"path"`
	Diff            []VulnFixDiffLine `json:"diff"`
	Note            string            `json:"note,omitempty"`
	Digest          string            `json:"digest"`
}

// VulnFixes is GET /api/v1/apps/{name}/vuln-fixes.
type VulnFixes struct {
	DeploymentID string    `json:"deployment_id,omitempty"`
	Repo         string    `json:"repo,omitempty"`
	Base         string    `json:"base,omitempty"`
	Fixes        []VulnFix `json:"fixes"`
	Reason       string    `json:"reason,omitempty"`
}

// VulnFixPullRequest is the opened pull request.
type VulnFixPullRequest struct {
	PullRequest *TestGatePullRequest `json:"pull_request,omitempty"`
	Branch      string               `json:"branch"`
	Note        string               `json:"note"`
}

func vulnFixPath(name string) string { return "/api/v1/apps/" + PathEscape(name) + "/vuln-fixes" }

// GetVulnFixes lists the dependency bumps for a deployment, by default the last good one.
func (c *Client) GetVulnFixes(ctx context.Context, name, deploymentID string) (VulnFixes, error) {
	// ref: cabb854b4b75
	p := vulnFixPath(name)
	if deploymentID != "" {
		p += "?" + url.Values{"deployment_id": {deploymentID}}.Encode()
	}
	return getJSON[VulnFixes](ctx, c, p)
}

// OpenVulnFixPullRequest opens a pull request for one reviewed bump.
func (c *Client) OpenVulnFixPullRequest(ctx context.Context, name, deploymentID, pkg, digest string) (VulnFixPullRequest, error) {
	var out VulnFixPullRequest
	err := c.do(ctx, http.MethodPost, vulnFixPath(name)+"/pull-request",
		map[string]string{"deployment_id": deploymentID, "package": pkg, "digest": digest}, &out)
	return out, err
}
