package mcptools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/experimental"
)

// Mode bounds which tool classes a server registers. The API token's own
// abilities still apply on top: a mode only shrinks what the model sees.
type Mode string

const (
	// ModeReadOnly registers read tools only.
	ModeReadOnly Mode = "read-only"
	// ModeStandard registers read and mutating tools, not destructive ones.
	ModeStandard Mode = "standard"
	// ModeFull registers every tool.
	ModeFull Mode = "full"

	// EnvMode names the env var that selects the Mode.
	EnvMode = "APP_MCP_MODE"
	// EnvToolsets names the env var that selects the toolsets.
	EnvToolsets = "APP_MCP_TOOLSETS"
	// EnvAllowWrite names the env var that exposes the confirm-gated write tools.
	EnvAllowWrite = "APP_MCP_ALLOW_WRITE"
	// EnvOutputSchemas names the env var that keeps outputSchema in tools/list
	// for levelrail-mcp, which omits it by default.
	EnvOutputSchemas = "APP_MCP_OUTPUT_SCHEMAS"
	// EnvToolProfile names the env var that selects the tool profile.
	EnvToolProfile = "APP_MCP_TOOL_PROFILE"

	// ProfileAgentCore is a small allowlist of the tools an agent needs to
	// ship and debug an app.
	ProfileAgentCore = "agent-core"
)

// agentCoreTools is the agent-core allowlist. Names not yet registered are
// ignored, so the profile tolerates tools that have not landed.
var agentCoreTools = map[string]struct{}{
	"list_apps": {}, "get_app_status": {}, "get_attention": {}, "deploy_app": {},
	"list_deploys": {}, "cancel_deploy": {}, "diagnose_app_failure": {},
	"query_logs": {}, "preflight_app": {}, "rollback_app": {},
	"get_app_env": {}, "set_app_env": {}, "unset_app_env": {}, "set_app_domains": {},
	"wait_for_deploy": {},
}

// AgentCoreTools returns the sorted agent-core allowlist.
func AgentCoreTools() []string {
	names := make([]string, 0, len(agentCoreTools))
	for n := range agentCoreTools {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// ParseMode parses a mode name, defaulting an empty value to standard.
func ParseMode(s string) (Mode, error) {
	switch m := Mode(strings.ToLower(strings.TrimSpace(s))); m {
	case "":
		return ModeStandard, nil
	case ModeReadOnly, ModeStandard, ModeFull:
		return m, nil
	default:
		return "", fmt.Errorf("unknown mcp mode %q, want %q, %q or %q", s, ModeReadOnly, ModeStandard, ModeFull)
	}
}

// ParseToolsets parses a comma separated toolset list; empty means all.
func ParseToolsets(s string) ([]string, error) {
	valid := map[string]struct{}{}
	for _, g := range Groups() {
		valid[g] = struct{}{}
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		g := strings.ToLower(strings.TrimSpace(part))
		if g == "" {
			continue
		}
		if _, ok := valid[g]; !ok {
			return nil, fmt.Errorf("unknown mcp toolset %q, want one of %s", g, strings.Join(Groups(), ", "))
		}
		out = append(out, g)
	}
	return out, nil
}

// Options selects the tools a server exposes.
type Options struct {
	Mode     Mode
	Toolsets []string
	// Profile, when set, replaces the mode's class filter with an allowlist.
	// Read-only mode still hides every non-read tool.
	Profile string
	// AllowWrite exposes the confirm-gated write tools. Off by default.
	AllowWrite bool
	// Dynamic starts the session with only the core tools plus the
	// list_toolsets, enable_toolset and disable_toolset meta tools.
	// Profile and Toolsets are ignored: enabling a toolset adds its tools
	// and sends tools/list_changed.
	Dynamic bool
	// OmitOutputSchemas drops outputSchema from tools/list. Results still
	// carry structured content; only the schema advertisement is left out.
	OmitOutputSchemas bool
	// AuditSink, when set, is told about every tools/call (names only).
	AuditSink AuditSink
	// TagAPICalls sends the tool name and argument names with every API
	// request, for the local stdio server whose calls the control plane
	// cannot otherwise attribute. Leave off in process, where AuditSink covers it.
	TagAPICalls bool
	// LocalFiles lets deploy_directory read folders from this process's disk.
	// Only the stdio server sets it: there the disk is the caller's own.
	LocalFiles bool

	probe *abilityProbe
}

// Summary reports what a server exposes.
type Summary struct {
	Dynamic  bool
	Mode     Mode
	Toolsets []string
	Profile  string
	Total    int
	Read     int
	Mutate   int
	Destruct int
}

// experimentalFeature returns the gated feature a tool belongs to, if any.
func experimentalFeature(name string, m Meta) (experimental.Feature, bool) {
	switch {
	case m.Group == "models":
		return experimental.AIModels, true
	case m.Group == "loadbalancer":
		return experimental.LoadBalancer, true
	case m.Group == "iac":
		return experimental.IaC, true
	case m.Group == pluginsGroup:
		return experimental.Plugins, true
	case m.Group == globalEnvironmentsGroup:
		return experimental.GlobalEnvironments, true
	case name == "list_roles":
		return experimental.AccessRoles, true
	case name == resourceAdviceTool:
		return experimental.ResourceAdvisor, true
	}
	return "", false
}

func (o Options) allows(name string, m Meta) bool {
	if f, gated := experimentalFeature(name, m); gated && !experimental.Enabled(f) {
		return false
	}
	if m.WriteGated() && !o.AllowWrite {
		return false
	}
	if o.Dynamic {
		return o.allowsMode(m)
	}
	if o.Profile != "" {
		if _, ok := profileTools[o.Profile][name]; !ok {
			return false
		}
		if o.Mode == ModeReadOnly && m.Class != ClassRead {
			return false
		}
		return o.allowsToolset(m)
	}
	return o.allowsMode(m) && o.allowsToolset(m)
}

func (o Options) allowsMode(m Meta) bool {
	switch o.Mode {
	case ModeReadOnly:
		return m.Class == ClassRead
	case ModeFull:
		return true
	default:
		return m.Class != ClassDestructive
	}
}

func (o Options) allowsToolset(m Meta) bool {
	if len(o.Toolsets) == 0 {
		return true
	}
	for _, g := range o.Toolsets {
		if g == m.Group {
			return true
		}
	}
	return false
}

func applyOptions(server *mcp.Server, client *apiclient.Client, opts Options) Summary {
	sum := Summary{Dynamic: opts.Dynamic, Mode: opts.Mode, Toolsets: opts.Toolsets, Profile: opts.Profile}
	var hidden []string
	for name, m := range toolTable {
		if !opts.allows(name, m) {
			hidden = append(hidden, name)
			continue
		}
		sum.Total++
		switch m.Class {
		case ClassRead:
			sum.Read++
		case ClassMutate:
			sum.Mutate++
		case ClassDestructive:
			sum.Destruct++
		}
	}
	sort.Strings(hidden)
	server.RemoveTools(hidden...)
	if opts.Dynamic {
		sum.Total = 0
		sum.Read, sum.Mutate, sum.Destruct = 0, 0, 0
		for name, m := range toolTable {
			if _, core := dynamicCoreTools[name]; !core || !opts.allows(name, m) {
				continue
			}
			sum.Total++
			switch m.Class {
			case ClassRead:
				sum.Read++
			case ClassMutate:
				sum.Mutate++
			case ClassDestructive:
				sum.Destruct++
			}
		}
		sum.Total += len(isToolsetMetaToolNames())
		sum.Read += len(isToolsetMetaToolNames())
		installDynamicToolsets(server, client, opts)
	}
	if opts.Profile == ProfileAgentCore || opts.OmitOutputSchemas {
		server.AddReceivingMiddleware(omitOutputSchemas)
	}
	return sum
}

// readOnlyArgsMiddleware refuses the writing form of a tool classed read, such as a presigned upload.
// Anything but an omitted method or GET is refused.
func readOnlyArgsMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		call, ok := req.(*mcp.CallToolRequest)
		if method != "tools/call" || !ok || call.Params == nil || call.Params.Name != "presign_bucket_object" {
			return next(ctx, method, req)
		}
		var args map[string]any
		if err := json.Unmarshal(call.Params.Arguments, &args); err != nil {
			return refusal(call.Params.Name, "the arguments could not be read"), nil
		}
		for k, v := range args {
			if strings.EqualFold(k, "method") && v != "" && v != http.MethodGet {
				return refusal(call.Params.Name, "this server is read-only, only GET URLs can be made"), nil
			}
		}
		return next(ctx, method, req)
	}
}
