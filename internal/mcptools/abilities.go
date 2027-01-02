package mcptools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	abilityRead           = "read"
	abilityReadSensitive  = "read:sensitive"
	abilityWrite          = "write"
	abilityWriteSensitive = "write:sensitive"
	abilityDeploy         = "deploy"
	abilityRoot           = "root"

	abilityProbeTimeout = 3 * time.Second
	abilityProbeTTL     = 30 * time.Second
)

// deployTierTools are the tools whose API route needs the deploy ability, not write.
var deployTierTools = map[string]struct{}{
	"deploy_app": {}, "deploy_compose": {}, "set_compose_choices": {}, "deploy_directory": {}, "deploy_template": {}, "run_app_command": {}, "rollback_app": {}, "rollback_app_to_deploy": {},
	"cancel_deploy": {}, "start_canary": {}, "promote_canary": {}, "abort_canary": {},
	"restart_app": {}, "retry_app_release": {}, "resume_app": {}, "retry_build": {}, "promote_app": {}, "deploy_release_group": {}, "rollback_release_group": {}, "set_archive_source": {}, "deploy_archive_source": {}, "set_shipped_comments": {}, "schedule_promote_if_healthy": {}, "approve_deploy_approval": {}, "reject_deploy_approval": {},
	"set_app_sleep": {}, "apply_compose_updates": {}, "reconfigure_template": {}, "clone_compose_stack": {},
	"redeploy_preview": {}, "create_preview": {}, "wake_preview": {}, "stop_preview": {}, "teardown_preview": {},
	"set_domain_maintenance": {}, "set_domain_redirect": {}, "set_domain_error_page": {},
	"run_smoke_checks": {},
}

// writeSensitiveTools are write tools whose API route needs write:sensitive, so a plain write token cannot call them.
var writeSensitiveTools = map[string]struct{}{
	"git_file_put": {}, "git_pr_open": {}, "git_export_app": {},
	"restart_database": {}, "stop_database": {}, "start_database": {}, "set_database_sleep": {},
	"restore_database_as_new": {}, "restore_volume_as_new": {}, "run_held_preview": {},
	"create_volume_backup": {}, "verify_backup": {},
	"set_database_backup_schedule": {}, "pause_database_backup": {}, "cancel_backup_run": {},
	"set_domain_wellknown_file": {}, "delete_domain_wellknown_file": {},
	"set_volume_backup_schedule": {},
}

// rootTierTools are tools whose API route needs the root ability, so a lesser token cannot call them.
var rootTierTools = map[string]struct{}{
	"plan_compose_move": {}, "get_compose_move": {}, "install_template_on_database": {}, "move_compose_stack": {},
	"get_security_reachability": {}, "list_export_destinations": {},
	"list_sso_connections": {}, "get_scim_status": {}, "list_sso_group_mappings": {},
	"cordon_node": {}, "drain_node": {}, "run_scheduled_task": {},
	"list_event_webhooks": {}, "test_event_webhook": {},
	"restart_plugin": {}, "replay_event_webhook_delivery": {},
	"run_go_live": {}, "renew_domain_certificate": {}, "add_scheduled_task": {}, "update_scheduled_task": {},
	"get_data_recovery_report": {}, "get_migration_rehearsal": {},
	"set_default_alert": {},
	"get_sandbox":       {}, "manage_sandbox": {},
}

// writeReadTools change nothing but their API route needs the write ability.
var writeReadTools = map[string]struct{}{"plan_go_live": {}}

// deployReadTools are read tools whose API route needs the deploy ability.
var deployReadTools = map[string]struct{}{"preview_compose": {}}

// anyAuthTools answer for any authenticated token, whatever its abilities.
var anyAuthTools = map[string]struct{}{"whoami": {}, aiControlStatusTool: {}}

// requiredAbilities returns the abilities that can each satisfy a tool, any one of them.
func requiredAbilities(name string, m Meta) []string {
	if _, ok := anyAuthTools[name]; ok || isToolsetMetaTool(name) {
		return nil
	}
	if _, ok := rootTierTools[name]; ok {
		return []string{abilityRoot}
	}
	if _, ok := writeReadTools[name]; ok {
		return []string{abilityWrite, abilityWriteSensitive}
	}
	if _, ok := deployReadTools[name]; ok {
		return []string{abilityDeploy}
	}
	if m.Class == ClassRead {
		// Credential-bearing reads stay hidden from a plain read token.
		if m.Sensitive() {
			return []string{abilityReadSensitive}
		}
		return []string{abilityRead, abilityReadSensitive}
	}
	if _, ok := deployTierTools[name]; ok {
		return []string{abilityDeploy}
	}
	if _, ok := writeSensitiveTools[name]; ok {
		return []string{abilityWriteSensitive}
	}
	return []string{abilityWrite, abilityWriteSensitive}
}

// abilityAllows reports whether a token holding abilities can call the tool. Empty abilities means unknown and allows all.
func abilityAllows(abilities []string, name string, m Meta) bool {
	if len(abilities) == 0 || slices.Contains(abilities, abilityRoot) {
		return true
	}
	need := requiredAbilities(name, m)
	if len(need) == 0 {
		return true
	}
	for _, a := range need {
		if slices.Contains(abilities, a) {
			return true
		}
	}
	return false
}

// abilityProbe reads the connected token's abilities, briefly cached.
type abilityProbe struct {
	client *apiclient.Client
	mu     sync.Mutex
	at     time.Time
	cached []string
}

// get returns nil when the abilities cannot be trusted to narrow the list: a read
// failure, or IAM policies that can grant resource-scoped access beyond the base abilities.
func (p *abilityProbe) get(ctx context.Context) []string {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.at.IsZero() && time.Since(p.at) < abilityProbeTTL {
		return p.cached
	}
	ctx, cancel := context.WithTimeout(ctx, abilityProbeTimeout)
	defer cancel()
	res, err := p.client.MyAccess(ctx)
	p.cached = nil
	if err == nil && len(res.Policies) == 0 {
		p.cached = res.Abilities
	}
	p.at = time.Now()
	return p.cached
}

// abilityMiddleware narrows tools/list to what the token can call and refuses tools/call
// for the same tools, since several hidden routes only need the plain read ability.
func abilityMiddleware(p *abilityProbe) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/call" {
				if call, ok := req.(*mcp.CallToolRequest); ok && call.Params != nil {
					// A tool a plain read token may call needs no probe, so ordinary reads cost no extra request.
					if m, known := toolTable[call.Params.Name]; known && !abilityAllows([]string{abilityRead}, call.Params.Name, m) {
						if abilities := p.get(ctx); len(abilities) > 0 && !abilityAllows(abilities, call.Params.Name, m) {
							return &mcp.CallToolResult{
								IsError: true,
								Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(`forbidden: {"tool":%q,"missing_ability":%q}`, call.Params.Name, requiredAbilities(call.Params.Name, m)[0])}},
							}, nil
						}
					}
				}
				return next(ctx, method, req)
			}
			if method != "tools/list" {
				return next(ctx, method, req)
			}
			res, err := next(ctx, method, req)
			list, ok := res.(*mcp.ListToolsResult)
			if err != nil || !ok {
				return res, err
			}
			abilities := p.get(ctx)
			if len(abilities) == 0 {
				return res, nil
			}
			filtered := *list
			filtered.Tools = make([]*mcp.Tool, 0, len(list.Tools))
			for _, t := range list.Tools {
				m, known := toolTable[t.Name]
				if !known || abilityAllows(abilities, t.Name, m) {
					filtered.Tools = append(filtered.Tools, t)
				}
			}
			return &filtered, nil
		}
	}
}

var needsAbilityPattern = regexp.MustCompile(`\(needs ([a-z:]+)\)`)

// forbiddenHint turns an ability 403 into a short structured error naming the missing ability and a read-only tool to use instead.
func forbiddenHint(tool string, err error) error {
	var apiErr *apiclient.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
		return err
	}
	match := needsAbilityPattern.FindStringSubmatch(apiErr.Message)
	if match == nil {
		return err
	}
	alt := "whoami"
	if m, ok := toolTable[tool]; ok && m.Class != ClassRead {
		alt = "plan_change"
	}
	return fmt.Errorf(`forbidden: {"missing_ability":%q,"use_instead":%q}`, match[1], alt)
}

// withForbiddenHint rewrites an ability 403 from a tool handler into forbiddenHint's short form.
func withForbiddenHint[In, Out any](tool string, h mcp.ToolHandlerFor[In, Out]) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		res, out, err := h(ctx, req, in)
		if err != nil {
			err = forbiddenHint(tool, err)
		}
		return res, out, err
	}
}
