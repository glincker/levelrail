package api

import (
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Fixed per page read lists, spelled exactly as the dashboard requests them
// (web/src/lib/pageBundle.ts mirrors them; a test keeps the two equal). Time
// ranged reads, streams and calls that need an id from another answer stay
// out: the client sends those itself. So does /apps/{name}/diagnose, which
// probes the container and is only read when an app is failing.
var appBundleTemplates = []string{
	"/api/v1/apps/{name}",
	"/api/v1/apps/{name}/alerts",
	"/api/v1/apps/{name}/analysis/reports?limit=20",
	"/api/v1/apps/{name}/cache",
	"/api/v1/apps/{name}/deploy-attempts",
	"/api/v1/apps/{name}/deploys",
	"/api/v1/apps/{name}/edge",
	"/api/v1/apps/{name}/failure-context",
	"/api/v1/apps/{name}/git-source",
	"/api/v1/apps/{name}/health-explain",
	"/api/v1/apps/{name}/health-score",
	"/api/v1/apps/{name}/jobs",
	"/api/v1/apps/{name}/labels",
	"/api/v1/apps/{name}/maintenance",
	"/api/v1/apps/{name}/network",
	"/api/v1/apps/{name}/notes",
	"/api/v1/apps/{name}/pending-changes",
	"/api/v1/apps/{name}/preview",
	"/api/v1/apps/{name}/preview/history",
	"/api/v1/apps/{name}/previews",
	"/api/v1/apps/{name}/publish-lock",
	"/api/v1/apps/{name}/releases",
	"/api/v1/apps/{name}/resource-recommendation",
	"/api/v1/apps/{name}/rollback-targets",
	"/api/v1/apps/{name}/secret-leaks",
	"/api/v1/apps/{name}/sleep",
	"/api/v1/apps/{name}/sleep/history?since=30d&limit=100",
	"/api/v1/apps/{name}/status",
	"/api/v1/apps/{name}/template-upgrade",
	"/api/v1/apps/{name}/timeline?limit=8",
	"/api/v1/apps/{name}/urls",
	"/api/v1/apps/{name}/visitors?window=24h",
	"/api/v1/apps/{name}/vitals",
	"/api/v1/audit-log?limit=50&path_under=%2Fapi%2Fv1%2Fapps%2F{name}",
	"/api/v1/backups/coverage",
	"/api/v1/builds/queue",
	"/api/v1/deploy-approvals?status=pending&service={name}",
	"/api/v1/deployments?app={name}&limit=3",
	"/api/v1/diagnose/app/{name}",
	"/api/v1/go-live/status",
	"/api/v1/me/preferences/ui-mode",
	"/api/v1/me/preferences/layout",
	"/api/v1/organizations",
	"/api/v1/plugin-panels?slot=app-detail",
	"/api/v1/settings/ingress/https",
	"/api/v1/settings/runtime?keys=build.max_parallel,containers.log_max_files,containers.log_max_size_mb,footprint.gc_percent,footprint.memlimit_percent,ui.mode",
	"/api/v1/setup/guide",
	"/api/v1/static-sites",
	"/api/v1/tags",
}

// The Logs page's side reads. The app, deploys and deploy attempts stay
// direct: the log stream waits for them, so a bundle must not delay them.
var logsBundleTemplates = []string{
	"/api/v1/apps/{name}/git-source",
	"/api/v1/apps/{name}/maintenance",
	"/api/v1/apps/{name}/network",
	"/api/v1/apps/{name}/publish-lock",
	"/api/v1/apps/{name}/rollback-targets",
	"/api/v1/apps/{name}/secret-leaks",
	"/api/v1/apps/{name}/sleep",
	"/api/v1/backups/coverage",
	"/api/v1/deploy-approvals?status=pending&service={name}",
	"/api/v1/diagnose/app/{name}",
	"/api/v1/go-live/status",
	"/api/v1/organizations",
	"/api/v1/static-sites",
}

var homeBundlePaths = []string{
	"/api/v1/alert-history?event=fired&limit=5",
	"/api/v1/apps-metrics",
	"/api/v1/apps-summary",
	"/api/v1/apps/resource-usage",
	"/api/v1/apps?limit=1",
	"/api/v1/apps?limit=12",
	"/api/v1/apps?limit=20",
	"/api/v1/apps?limit=8",
	"/api/v1/apps?status=failing&limit=8",
	"/api/v1/cloud-accounts",
	"/api/v1/clusters",
	"/api/v1/dashboards",
	"/api/v1/dashboards/templates",
	"/api/v1/databases",
	"/api/v1/functions?window=1h",
	"/api/v1/gpus",
	"/api/v1/imports/platform/databases",
	"/api/v1/me/preferences/ui-mode",
	"/api/v1/me/preferences/layout",
	"/api/v1/nodes/resource-usage",
	"/api/v1/plugin-panels?slot=dashboard",
	"/api/v1/settings/runtime?keys=build.max_parallel,containers.log_max_files,containers.log_max_size_mb,footprint.gc_percent,footprint.memlimit_percent,ui.mode",
	"/api/v1/setup/guide",
	"/api/v1/static-sites",
	"/api/v1/system/mode-suggestion",
	"/api/v1/traffic/summary",
	"/api/v1/updates/auto",
	"/api/v1/usage/summary",
}

// An app name that does not fit this is never spliced into a path.
var pageBundleAppName = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func appBundlePaths(r *http.Request) []string {
	// ref: 389cfde5fb42
	name := r.PathValue("name")
	if !pageBundleAppName.MatchString(name) {
		return nil
	}
	templates := appBundleTemplates
	if r.URL.Query().Get("view") == "logs" {
		templates = logsBundleTemplates
	}
	out := make([]string, len(templates))
	for i, t := range templates {
		out[i] = strings.ReplaceAll(t, "{name}", name)
	}
	return out
}

func homeBundleList(*http.Request) []string { return homeBundlePaths }
