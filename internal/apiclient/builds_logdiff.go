package apiclient

import (
	"context"
	"net/url"
)

// BuildLogDivergence is the first line only the newer build printed.
type BuildLogDivergence struct {
	Line    int      `json:"line"`
	Text    string   `json:"text"`
	Context []string `json:"context"`
}

// BuildPackageChange is one package whose printed version differs.
type BuildPackageChange struct {
	Name   string `json:"name"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// BuildLogDiffStage is one build stage whose outcome or cache use differs.
type BuildLogDiffStage struct {
	Stage      string `json:"stage"`
	Before     string `json:"before,omitempty"`
	After      string `json:"after,omitempty"`
	CacheAfter string `json:"cache_after,omitempty"`
}

// BuildLogDiff is GET /api/v1/apps/{app}/builds/{id}/log-diff.
type BuildLogDiff struct {
	BuildID         string               `json:"build_id"`
	AgainstID       string               `json:"against_id"`
	AgainstCommit   string               `json:"against_commit,omitempty"`
	Identical       bool                 `json:"identical"`
	FirstStage      *BuildLogDiffStage   `json:"first_divergent_stage,omitempty"`
	FirstDivergence *BuildLogDivergence  `json:"first_divergence,omitempty"`
	NewWarnings     []string             `json:"new_warnings"`
	NewErrors       []string             `json:"new_errors"`
	ChangedPackages []BuildPackageChange `json:"changed_packages"`
	NewLines        int                  `json:"new_lines"`
	MissingLines    int                  `json:"missing_lines"`
}

// GetBuildLogDiff compares a build's log with another build of the same app, by
// default the last good one before it.
func (c *Client) GetBuildLogDiff(ctx context.Context, app, id, against string) (BuildLogDiff, error) {
	// ref: c5886908af45
	path := "/api/v1/apps/" + url.PathEscape(app) + "/builds/" + url.PathEscape(id) + "/log-diff"
	if against != "" {
		path += "?" + url.Values{"against": {against}}.Encode()
	}
	return getJSON[BuildLogDiff](ctx, c, path)
}
