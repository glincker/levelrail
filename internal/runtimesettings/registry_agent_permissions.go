package runtimesettings

// Keys for what AI agents may change. The "agent." prefix keeps agents from writing them.
const (
	KeyAgentWriteScope          = "agent.write_scope"
	KeyAgentWriteProjects       = "agent.write_projects"
	KeyAgentDestructiveApproval = "agent.destructive_approval"
)

// Values of KeyAgentWriteScope.
const (
	AgentWriteScopeAll      = "all"
	AgentWriteScopeProjects = "projects"
)

func init() {
	// ref: 6c9abc4113c6
	Register(Definition{
		Key: KeyAgentWriteScope, Category: CategorySecurity, Kind: KindString, Default: AgentWriteScopeAll,
		Env: "APP_AGENT_WRITE_SCOPE", Apply: ApplyLive, Risk: RiskWeakensSecurity, FailClosed: true,
		AllowedStrings: []string{AgentWriteScopeAll, AgentWriteScopeProjects},
		StrengthOrder:  []string{AgentWriteScopeAll, AgentWriteScopeProjects},
		Title:          "AI agents: where they may write",
		Description:    "all: agents write wherever their token and the AI control mode allow. projects: agents write only inside the listed projects; reads are unchanged. For read only access use the AI control mode observe.",
	})
	Register(Definition{
		Key: KeyAgentWriteProjects, Category: CategorySecurity, Kind: KindStringList, Default: "",
		Env: "APP_AGENT_WRITE_PROJECTS", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		Title:       "AI agents: writable projects",
		Description: "Project ids agents may write to when the write scope is projects. Empty means no writes at all in that scope.",
	})
	Register(Definition{
		Key: KeyAgentDestructiveApproval, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_AGENT_DESTRUCTIVE_APPROVAL", Apply: ApplyLive, FailClosed: true,
		Title:       "AI agents: approve destructive actions",
		Description: "Every delete, rollback, stop, restore, prune and similar request from an agent waits for a person. One approval lets the same request run once; unanswered requests expire and never run.",
	})
}
