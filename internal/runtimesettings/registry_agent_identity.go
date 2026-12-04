package runtimesettings

// Keys for AI agent identity lifetimes. The "agent." prefix keeps agents from writing them.
const (
	KeyAgentIdentityDefaultDays = "agent.identity_default_days"
	KeyAgentIdentityMaxDays     = "agent.identity_max_days"
)

func init() {
	// ref: 6c52952ddbb8
	Register(Definition{
		Key: KeyAgentIdentityDefaultDays, Category: CategorySecurity, Kind: KindInt, Default: "30",
		Env: "APP_AGENT_IDENTITY_DEFAULT_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 90),
		Title:       "AI agents: default lifetime",
		Description: "Days a new AI agent identity lasts when no lifetime is chosen, from 1 to 90. Never longer than the maximum lifetime.",
	})
	Register(Definition{
		Key: KeyAgentIdentityMaxDays, Category: CategorySecurity, Kind: KindInt, Default: "90",
		Env: "APP_AGENT_IDENTITY_MAX_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 90),
		Title:       "AI agents: maximum lifetime",
		Description: "Longest lifetime in days an AI agent identity can be created with, from 1 to 90. Existing agents keep their expiry.",
	})
}
