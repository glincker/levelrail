package apiclient

import (
	"net/url"
	"strings"
)

// AppWebURL is the dashboard page of an app under base (see PublicURL), or "" when either is unknown.
func AppWebURL(base, app string) string {
	// ref: 9bf892eb0617
	base = strings.TrimRight(base, "/")
	if base == "" || app == "" {
		return ""
	}
	return base + "/apps/" + url.PathEscape(app)
}

// DeployWebURL is the dashboard view of one deploy under base, or "" when either is unknown.
func DeployWebURL(base, deployID string) string {
	base = strings.TrimRight(base, "/")
	if base == "" || deployID == "" {
		return ""
	}
	return base + "/deployments?d=" + url.QueryEscape(deployID)
}
