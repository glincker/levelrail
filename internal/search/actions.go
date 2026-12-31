package search

import (
	"context"
	"strings"
)

// Scope says what an action targets.
type Scope string

// Action scopes.
const (
	ScopeApp      Scope = "app"
	ScopeDatabase Scope = "database"
	ScopeGlobal   Scope = "global"
	// ScopeVolumeApp is an app that has a volume.
	ScopeVolumeApp Scope = "volume-app"
)

// kind is the document kind the scope targets; empty for global actions.
func (s Scope) kind() Kind {
	switch s {
	case ScopeApp, ScopeVolumeApp:
		return KindApp
	case ScopeDatabase:
		return KindDatabase
	}
	return ""
}

// ActionDef is one entry of the action registry. Ability and Confirm mirror
// the route the action calls, so a hit never offers more than the API allows.
type ActionDef struct {
	ID       string
	Title    string
	Keywords string
	// Verb is the parsed verb that asks for this action; empty when no single verb does.
	Verb    Verb
	Scope   Scope
	Ability string
	Confirm bool
	Href    string
	// CLI is the command without the program name; it may contain {name} and {domain}.
	CLI string
	// MCPTool is the MCP tool that performs the action; empty when none exists or when the
	// closest one does more, as set_app_domains does by replacing the whole list.
	MCPTool string
	// MCPNeeds are inputs the agent must supply on top of the target name.
	MCPNeeds []string
}

// Abilities used by the registry; the strings match internal/api's constants.
const (
	abilityRead           = "read"
	abilityWrite          = "write"
	abilityWriteSensitive = "write:sensitive"
	abilityDeploy         = "deploy"
	abilityRoot           = "root"
)

// Actions is the registry. Href may contain {name}.
var Actions = []ActionDef{
	{ID: "app.deploy", Title: "Deploy", Keywords: "deploy release ship redeploy", Verb: VerbDeploy, Scope: ScopeApp, Ability: abilityDeploy, Confirm: true, Href: "/apps/{name}?action=deploy", CLI: "apps deploy {name} --image IMAGE", MCPTool: "deploy_app", MCPNeeds: []string{"image"}},
	{ID: "app.restart", Title: "Restart", Keywords: "restart reboot bounce", Verb: VerbRestart, Scope: ScopeApp, Ability: abilityDeploy, Confirm: true, Href: "/apps/{name}?action=restart", CLI: "apps restart {name}", MCPTool: "restart_app"},
	{ID: "app.logs", Title: "Open logs for", Keywords: "logs tail output", Verb: VerbLogs, Scope: ScopeApp, Ability: abilityRead, Href: "/apps/{name}/logs", CLI: "apps logs {name}", MCPTool: "get_app_logs"},
	{ID: "app.rollback", Title: "Rollback", Keywords: "rollback revert previous", Verb: VerbRollback, Scope: ScopeApp, Ability: abilityDeploy, Confirm: true, Href: "/apps/{name}/deploys?action=rollback", CLI: "apps rollback {name}", MCPTool: "rollback_app_to_deploy", MCPNeeds: []string{"deploy_id"}},
	{ID: "app.stop", Title: "Stop", Keywords: "stop halt pause", Verb: VerbStop, Scope: ScopeApp, Ability: abilityDeploy, Confirm: true, Href: "/apps/{name}?action=stop", CLI: "apps stop {name}"},
	{ID: "app.start", Title: "Start", Keywords: "start resume unpause", Verb: VerbStart, Scope: ScopeApp, Ability: abilityDeploy, Confirm: true, Href: "/apps/{name}?action=start", CLI: "apps start {name}"},
	{ID: "app.diagnose", Title: "Diagnose", Keywords: "diagnose debug troubleshoot why down failing crash", Verb: VerbDiagnose, Scope: ScopeApp, Ability: abilityRead, Href: "/apps/{name}/overview", CLI: "apps diagnose {name}", MCPTool: "diagnose_app_failure"},
	{ID: "app.add-domain", Title: "Add a domain to", Keywords: "add domain hostname dns", Verb: VerbAdd, Scope: ScopeApp, Ability: abilityWrite, Href: "/apps/{name}/domains", CLI: "apps domains add {name} {domain}"},
	{ID: "db.backup-now", Title: "Back up now", Keywords: "backup now snapshot dump", Verb: VerbBackup, Scope: ScopeDatabase, Ability: abilityWriteSensitive, Confirm: true, Href: "/databases/{name}?action=backup", CLI: "backups trigger {name}"},
	{ID: "db.restart", Title: "Restart database", Keywords: "restart reboot bounce", Verb: VerbRestart, Scope: ScopeDatabase, Ability: abilityWriteSensitive, Confirm: true, Href: "/databases/{name}?action=restart", CLI: "databases restart {name}"},
	{ID: "db.start", Title: "Start database", Keywords: "start resume unpause", Verb: VerbStart, Scope: ScopeDatabase, Ability: abilityWriteSensitive, Confirm: true, Href: "/databases/{name}?action=start", CLI: "databases start {name}"},
	{ID: "db.stop", Title: "Stop database", Keywords: "stop halt pause", Verb: VerbStop, Scope: ScopeDatabase, Ability: abilityWriteSensitive, Confirm: true, Href: "/databases/{name}?action=stop", CLI: "databases stop {name}"},
	{ID: "app.backup", Title: "Back up data of", Keywords: "backup snapshot volume app data", Verb: VerbBackup, Scope: ScopeVolumeApp, Ability: abilityWriteSensitive, Href: "/apps/{name}/volumes"},
	{ID: "app.terminal", Title: "Open a terminal in", Keywords: "terminal shell exec console ssh", Scope: ScopeApp, Ability: abilityRoot, Href: "/apps/{name}/exec", CLI: "apps console {name}"},
	{ID: "global.protect-all", Title: "Protect everything with backups", Keywords: "protect all backups schedule everything", Scope: ScopeGlobal, Ability: abilityWriteSensitive, Href: "/backups"},
	{ID: "global.invite", Title: "Invite a teammate", Keywords: "invite user teammate member", Scope: ScopeGlobal, Ability: abilityWrite, Href: "/settings/users"},
	{ID: "global.connect-git", Title: "Connect a Git provider", Keywords: "connect git github gitlab gitea repository", Scope: ScopeGlobal, Ability: abilityRoot, Href: "/settings/git-connections"},
	{ID: "global.new-app", Title: "Create a new app", Keywords: "new app create deploy", Scope: ScopeGlobal, Ability: abilityWrite, Href: "/apps/new"},
	{ID: "global.add-node", Title: "Add a node", Keywords: "add node server enroll join", Scope: ScopeGlobal, Ability: abilityRoot, Href: "/nodes"},
	{ID: "global.dashboard-url", Title: "Set the dashboard URL", Keywords: "dashboard url public url address hostname https", Scope: ScopeGlobal, Ability: abilityRoot, Href: "/settings/platform/addresses"},
	{ID: "global.tunnel", Title: "Set up a Cloudflare tunnel", Keywords: "tunnel cloudflared cloudflare tunnel no open ports nat", Scope: ScopeGlobal, Ability: abilityRoot, Href: "/settings/cloudflare-tunnel"},
	{ID: "global.free-disk", Title: "Free disk space", Keywords: "disk full free space cleanup prune storage", Scope: ScopeGlobal, Ability: abilityRoot, Href: "/storage?drawer=cleanup"},
	{ID: "global.updates", Title: "Check for updates", Keywords: "update updates upgrade version release", Scope: ScopeGlobal, Ability: abilityRoot, Href: "/update-center"},
	{ID: "global.control-plane-backup", Title: "Back up the control plane", Keywords: "control plane backup disaster recovery export", Scope: ScopeGlobal, Ability: abilityRoot, Href: "/settings/control-plane-backup"},
	{ID: "global.domains", Title: "View domains", Keywords: "domain domains custom domain dns certificates", Scope: ScopeGlobal, Ability: abilityRead, Href: "/domains"},
}

// ActionsProvider emits the registry once per target resource.
type ActionsProvider struct {
	AppNames      func(ctx context.Context) ([]string, error)
	DatabaseNames func(ctx context.Context) ([]string, error)
	// VolumeAppNames is optional; without it no volume action is listed.
	VolumeAppNames func(ctx context.Context) ([]string, error)
}

// Kind implements Provider.
func (ActionsProvider) Kind() Kind { return KindAction }

// Docs implements Provider.
func (p ActionsProvider) Docs(ctx context.Context) ([]Doc, error) {
	apps, err := p.AppNames(ctx)
	if err != nil {
		return nil, err
	}
	dbs, err := p.DatabaseNames(ctx)
	if err != nil {
		return nil, err
	}
	var volumeApps []string
	if p.VolumeAppNames != nil {
		if volumeApps, err = p.VolumeAppNames(ctx); err != nil {
			return nil, err
		}
	}
	var out []Doc
	for _, a := range Actions {
		switch a.Scope {
		case ScopeApp:
			for _, n := range apps {
				out = append(out, a.doc(n))
			}
		case ScopeVolumeApp:
			for _, n := range volumeApps {
				out = append(out, a.doc(n))
			}
		case ScopeDatabase:
			for _, n := range dbs {
				out = append(out, a.doc(n))
			}
		default:
			out = append(out, a.doc(a.ID))
		}
	}
	return out, nil
}

var actionByID = func() map[string]ActionDef {
	m := make(map[string]ActionDef, len(Actions))
	for _, a := range Actions {
		m[a.ID] = a
	}
	return m
}()

// actionCall tells an agent which MCP tool to call for an action hit and with
// what; the target name is filled in, MCPNeeds lists what it must still supply.
func actionCall(d Doc) (tool string, args map[string]string, needs []string) {
	def, ok := actionByID[d.ActionID]
	if !ok || def.MCPTool == "" {
		return "", nil, nil
	}
	return def.MCPTool, map[string]string{"name": d.Name}, def.MCPNeeds
}

// cliCall is the command line for an action hit, without the program name.
func cliCall(d Doc) string {
	domain := d.arg
	if domain == "" {
		domain = "DOMAIN"
	}
	return strings.NewReplacer("{name}", d.Name, "{domain}", domain).Replace(actionByID[d.ActionID].CLI)
}

// doc is the index entry of the action on one target; a global action targets its own ID.
func (a ActionDef) doc(name string) Doc {
	d := Doc{
		Ref: "action:" + a.ID, Kind: KindAction, Title: a.Title, Body: a.Keywords, Prefix: "global:", Name: name,
		Ability: a.Ability, Confirm: a.Confirm, Href: strings.ReplaceAll(a.Href, "{name}", name), ActionID: a.ID,
	}
	switch a.Scope.kind() {
	case KindApp:
		d.Prefix, d.App = "app:", name
	case KindDatabase:
		d.Prefix = "database:"
	default:
		return d
	}
	d.Ref += ":" + name
	d.Title += " " + name
	return d
}
