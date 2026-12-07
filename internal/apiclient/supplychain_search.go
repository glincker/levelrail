package apiclient

import (
	"context"
	"net/url"
	"strconv"
)

// SupplyChainSearchAdvisory is one finding that touches a matched package.
type SupplyChainSearchAdvisory struct {
	ID           string `json:"id"`
	Severity     string `json:"severity,omitempty"`
	FixedVersion string `json:"fixed_version,omitempty"`
}

// SupplyChainSearchMatch is one package of one running app.
type SupplyChainSearchMatch struct {
	App           string                      `json:"app"`
	DeploymentID  string                      `json:"deployment_id"`
	Package       string                      `json:"package,omitempty"`
	Version       string                      `json:"version,omitempty"`
	Type          string                      `json:"type,omitempty"`
	FixedVersions []string                    `json:"fixed_versions"`
	Advisories    []SupplyChainSearchAdvisory `json:"advisories"`
}

// SupplyChainUnsearchedApp is a running app the answer does not fully cover.
type SupplyChainUnsearchedApp struct {
	App    string `json:"app"`
	Reason string `json:"reason"`
}

// SupplyChainSearchCoverage says how much of the visible fleet the answer covers.
type SupplyChainSearchCoverage struct {
	RunningApps     int                        `json:"running_apps"`
	SearchedApps    int                        `json:"searched_apps"`
	UnsearchedTotal int                        `json:"unsearched_total"`
	Unsearched      []SupplyChainUnsearchedApp `json:"unsearched"`
}

// SupplyChainSearchResult is GET /api/v1/supply-chain/search's body.
type SupplyChainSearchResult struct {
	Query     string                    `json:"query"`
	Kind      string                    `json:"kind"`
	Version   string                    `json:"version,omitempty"`
	Matches   []SupplyChainSearchMatch  `json:"matches"`
	Truncated bool                      `json:"truncated"`
	Limit     int                       `json:"limit"`
	Coverage  SupplyChainSearchCoverage `json:"coverage"`
}

// SupplyChainSearchRequest filters a fleet search; empty fields are omitted.
type SupplyChainSearchRequest struct {
	Query   string
	Kind    string
	Version string
	Limit   int
}

// SearchSupplyChain calls GET /api/v1/supply-chain/search.
func (c *Client) SearchSupplyChain(ctx context.Context, req SupplyChainSearchRequest) (SupplyChainSearchResult, error) {
	// ref: 2be5df0f564b
	q := url.Values{"q": {req.Query}}
	if req.Kind != "" {
		q.Set("kind", req.Kind)
	}
	if req.Version != "" {
		q.Set("version", req.Version)
	}
	if req.Limit > 0 {
		q.Set("limit", strconv.Itoa(req.Limit))
	}
	return getJSON[SupplyChainSearchResult](ctx, c, "/api/v1/supply-chain/search?"+q.Encode())
}
