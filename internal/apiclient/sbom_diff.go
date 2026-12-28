package apiclient

import (
	"context"
	"net/url"
)

// SBOMDiffPackage is one package gained or lost.
type SBOMDiffPackage struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Type    string `json:"type,omitempty"`
	License string `json:"license,omitempty"`
}

// SBOMDiffChange is one package whose version differs.
type SBOMDiffChange struct {
	Name        string `json:"name"`
	Type        string `json:"type,omitempty"`
	From        string `json:"from"`
	To          string `json:"to"`
	FromLicense string `json:"from_license,omitempty"`
	ToLicense   string `json:"to_license,omitempty"`
}

// SBOMDiff is GET /api/v1/apps/{name}/sbom-diff.
type SBOMDiff struct {
	State          string            `json:"state"`
	Note           string            `json:"note,omitempty"`
	FromDeployment string            `json:"from_deployment,omitempty"`
	ToDeployment   string            `json:"to_deployment,omitempty"`
	Added          []SBOMDiffPackage `json:"added"`
	Removed        []SBOMDiffPackage `json:"removed"`
	Changed        []SBOMDiffChange  `json:"changed"`
	NewLicenses    []string          `json:"new_licenses"`
	Truncated      bool              `json:"truncated"`
}

// SBOMDiffQuery picks what to compare; the zero value is the last two releases.
type SBOMDiffQuery struct {
	From, To, Against, Image string
}

// GetSBOMDiff calls GET /api/v1/apps/{name}/sbom-diff.
func (c *Client) GetSBOMDiff(ctx context.Context, name string, q SBOMDiffQuery) (SBOMDiff, error) {
	// ref: eac13d5a4d96
	v := url.Values{}
	for k, s := range map[string]string{"from": q.From, "to": q.To, "against": q.Against, "image": q.Image} {
		if s != "" {
			v.Set(k, s)
		}
	}
	return getJSON[SBOMDiff](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/sbom-diff?"+v.Encode())
}
