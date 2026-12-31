package mcpmeta

import "sort"

// AgentCoreTools is the agent-core allowlist. Names not yet registered are
// ignored, so the profile tolerates tools that have not landed.
var AgentCoreTools = map[string]struct{}{
	"list_apps": {}, "get_app_status": {}, "get_attention": {}, "deploy_app": {},
	"list_deploys": {}, "cancel_deploy": {}, "diagnose_app_failure": {},
	"query_logs": {}, "preflight_app": {}, "rollback_app": {},
	"get_app_env": {}, "set_app_env": {}, "unset_app_env": {}, "set_app_domains": {},
	"wait_for_deploy": {},
}

// CoreTools is the always-listed core of a progressive session: the agent
// core plus the lookups needed before picking a toolset.
var CoreTools = func() map[string]struct{} {
	core := map[string]struct{}{"get_app": {}, "whoami": {}, "search": {}}
	for n := range AgentCoreTools {
		core[n] = struct{}{}
	}
	return core
}()

// DynamicCoreTools returns CoreTools sorted by name.
func DynamicCoreTools() []string {
	names := make([]string, 0, len(CoreTools))
	for n := range CoreTools {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
