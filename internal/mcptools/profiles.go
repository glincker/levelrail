package mcptools

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Job profiles: allowlists for one kind of work. The mode, the write gate and
// the token's abilities still apply on top.
const (
	ProfileCoding   = "coding"
	ProfileIncident = "incident"
	// ProfileReview holds read tools only.
	ProfileReview = "review"
)

var profileTools = map[string]map[string]struct{}{
	ProfileAgentCore: agentCoreTools,
	ProfileCoding: toolSet(
		"list_apps", "get_app", "get_app_status", "get_server_context", "preflight_app",
		"deploy_app", "wait_for_deploy", "list_deploys", "get_deploy", "cancel_deploy", "rollback_app",
		"wait_for_deploy_approval",
		"get_app_env", "set_app_env", "unset_app_env", "query_logs", "diagnose_app_failure",
		"list_preview_environments", "create_preview", "wait_for_preview", "redeploy_preview",
	),
	ProfileIncident: toolSet(
		"get_attention", "list_apps", "get_app_status", "failure_context", "investigate_app",
		"diagnose_app_failure", "query_logs", "get_app_logs", "search_all_logs", "log_volume", "log_signatures",
		"get_app_timeline", "get_deploy_timeline", "get_deploy_why", "list_deploys", "get_deploy",
		"get_outage_report", "restart_app", "resume_app", "rollback_app", "wait_for_deploy",
	),
	ProfileReview: toolSet(
		"list_apps", "get_app", "get_app_status", "get_attention", "preflight_app",
		"list_deploys", "get_deploy", "compare_deploys", "get_deploy_timeline", "get_app_timeline",
		"preview_promote_app", "list_deploy_approvals", "get_deploy_approval", "wait_for_deploy_approval",
		"get_deploy_vulnerabilities", "get_deploy_sbom", "failure_context", "query_logs",
	),
}

func toolSet(names ...string) map[string]struct{} {
	// ref: 2247d391e3b8
	set := make(map[string]struct{}, len(names))
	for _, n := range names {
		set[n] = struct{}{}
	}
	return set
}

// Profiles returns the profile names, agent-core first.
func Profiles() []string {
	return []string{ProfileAgentCore, ProfileCoding, ProfileIncident, ProfileReview}
}

// ProfileTools returns the sorted allowlist of a profile, nil when unknown.
func ProfileTools(profile string) []string {
	var names []string
	for n := range profileTools[profile] {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// ParseToolProfile validates a tool profile name; empty means no profile.
func ParseToolProfile(s string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(s))
	if p == "" || slices.Contains(Profiles(), p) {
		return p, nil
	}
	return "", fmt.Errorf("unknown mcp tool profile %q, want one of %s", s, strings.Join(Profiles(), ", "))
}
