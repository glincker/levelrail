package runtimesettings

// Keys for AI agent identity lifetimes and sign-in. The "agent." prefix keeps agents from writing them.
const (
	KeyAgentIdentityDefaultDays = "agent.identity_default_days"
	KeyAgentIdentityMaxDays     = "agent.identity_max_days"

	KeyAgentSignInEnabled        = "agent.sign_in_enabled"
	KeyAgentSignInCodeTTLSeconds = "agent.sign_in_code_ttl_seconds"
	KeyAgentSignInPollSeconds    = "agent.sign_in_poll_interval_seconds"
	KeyAgentSignInStartPerIPHour = "agent.sign_in_start_per_ip_per_hour"
	KeyAgentSignInPendingMax     = "agent.sign_in_pending_max"
	KeyAgentSignInPendingPerIP   = "agent.sign_in_pending_per_ip_max"
	KeyAgentSignInApprovers      = "agent.sign_in_approvers"
	KeyAgentSignInApproverMisses = "agent.sign_in_approver_misses_per_hour"
)

// Who may approve an AI agent sign-in request.
const (
	AgentSignInApproversAny    = "any"
	AgentSignInApproversAdmins = "admins"
)

// AgentSignInPollMaxSeconds is the widest poll interval, set or reached by slow_down.
const AgentSignInPollMaxSeconds = 60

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
	Register(Definition{
		Key: KeyAgentSignInEnabled, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_AGENT_SIGN_IN_ENABLED", Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true, FailClosed: true,
		Title:       "AI agents: allow sign-in requests",
		Description: "Lets an AI agent ask to sign in and wait for a person to approve it. Off unless you turn it on. Turning it off refuses new requests and polling at once.",
	})
	registerLimit(Definition{
		Key: KeyAgentSignInCodeTTLSeconds, Category: CategorySecurity, Default: "600", Env: "APP_AGENT_SIGN_IN_CODE_TTL_SECONDS", Apply: ApplyLive,
		Title:       "AI agents: sign-in code lifetime",
		Description: "Seconds a sign-in request waits for approval and pickup, from 60 to 1800. Applies to requests made after the change.",
	}, 60, 1800)
	registerLimit(Definition{
		Key: KeyAgentSignInPollSeconds, Category: CategorySecurity, Default: "5", Env: "APP_AGENT_SIGN_IN_POLL_INTERVAL_SECONDS", Apply: ApplyLive,
		Title:       "AI agents: sign-in poll interval",
		Description: "Seconds a waiting agent must leave between polls, from 1 to 60. Polling sooner doubles its interval.",
	}, 1, AgentSignInPollMaxSeconds)
	registerLimit(Definition{
		Key: KeyAgentSignInStartPerIPHour, Category: CategorySecurity, Default: "10", Env: "APP_AGENT_SIGN_IN_START_PER_IP_PER_HOUR", Apply: ApplyLive,
		Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		Title:       "AI agents: sign-in requests per address",
		Description: "How many sign-in requests one network address (one /64 for IPv6) may start in an hour, from 1 to 100.",
	}, 1, 100)
	registerLimit(Definition{
		Key: KeyAgentSignInPendingMax, Category: CategorySecurity, Default: "100", Env: "APP_AGENT_SIGN_IN_PENDING_MAX", Apply: ApplyLive,
		Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		Title:       "AI agents: pending sign-in requests",
		Description: "How many sign-in requests may wait for approval across the instance at once, from 1 to 500.",
	}, 1, 500)
	registerLimit(Definition{
		Key: KeyAgentSignInPendingPerIP, Category: CategorySecurity, Default: "3", Env: "APP_AGENT_SIGN_IN_PENDING_PER_IP_MAX", Apply: ApplyLive,
		Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		Title:       "AI agents: pending sign-in requests per address",
		Description: "How many sign-in requests from one network address (one /64 for IPv6) may wait for approval at once, from 1 to 50.",
	}, 1, 50)
	Register(Definition{
		Key: KeyAgentSignInApprovers, Category: CategorySecurity, Kind: KindString, Default: AgentSignInApproversAny,
		Env: "APP_AGENT_SIGN_IN_APPROVERS", Apply: ApplyLive, Risk: RiskWeakensSecurity, FailClosed: true,
		AllowedStrings: []string{AgentSignInApproversAny, AgentSignInApproversAdmins},
		StrengthOrder:  []string{AgentSignInApproversAny, AgentSignInApproversAdmins},
		Title:          "AI agents: who may approve sign-in",
		Description:    "Any signed-in user may approve an AI agent within their own abilities, or only administrators.",
	})
	registerLimit(Definition{
		Key: KeyAgentSignInApproverMisses, Category: CategorySecurity, Default: "10", Env: "APP_AGENT_SIGN_IN_APPROVER_MISSES_PER_HOUR", Apply: ApplyLive,
		Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		Title:       "AI agents: wrong sign-in codes per person",
		Description: "How many unknown or used AI agent sign-in codes one person may enter in an hour before lookups pause, from 1 to 100.",
	}, 1, 100)
}
