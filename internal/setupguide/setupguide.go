// Package setupguide derives the Get started checklist from real instance
// state. It is pure: callers gather an Input, Derive returns the guide.
package setupguide

import "strings"

// StepID names one checklist step.
type StepID string

// Step identifiers, in presentation order.
const (
	StepSecureAdmin    StepID = "secure_admin"
	StepSignInRecovery StepID = "sign_in_recovery"
	StepSecurityReview StepID = "security_review"
	StepPublicAddress  StepID = "public_address"
	StepGitProvider    StepID = "git_provider"
	StepConnectNode    StepID = "connect_node"
	StepFirstApp       StepID = "first_app"
	StepAccess         StepID = "access"
	StepFirstDatabase  StepID = "first_database"
	StepConnectAgent   StepID = "connect_agent"
	StepAppDomain      StepID = "app_domain"
	StepDNS            StepID = "dns"
	StepTLS            StepID = "tls"
	StepBackupTarget   StepID = "backup_target"
	StepFirstBackup    StepID = "first_backup"
	StepVerifiedBackup StepID = "verified_restore"
	StepNotifications  StepID = "notifications"
	StepTeammate       StepID = "teammate"
	StepUpgrades       StepID = "upgrades"
	// StepOnboarding is per user: the signed-in account's own first-run flow.
	StepOnboarding StepID = "onboarding"
)

// State is a step's current state.
type State string

// Step states.
const (
	StateTodo          State = "todo"
	StateInProgress    State = "in_progress"
	StateDone          State = "done"
	StateSkipped       State = "skipped"
	StateNotApplicable State = "not_applicable"
)

// Reason codes explain why a step is not applicable or only partly done.
const (
	ReasonTLSUpstream  = "tls_terminated_upstream"
	ReasonProxyMode    = "proxy_mode"
	ReasonUnavailable  = "unavailable"
	ReasonHTTPOnly     = "http_only"
	ReasonNoRules      = "no_alert_rule"
	ReasonCertsPending = "certificates_pending"
	ReasonACMEOff      = "acme_disabled"
	ReasonManual       = "marked_done"
	ReasonAccess       = "access_incomplete"
)

// Override values an operator can record.
const (
	OverrideSkipped = "skipped"
	OverrideDone    = "done"
)

// DomainTLS is one attached app domain and whether it has a healthy cert.
type DomainTLS struct {
	Name        string
	CertHealthy bool
}

// Input is everything Derive needs. Zero values mean "nothing set up yet".
type Input struct {
	SecuredAdmin bool
	// EmailConfigured and SignInApprover say a new browser can be approved
	// without a dashboard that is already open: email can be sent, or a CLI
	// token holds signin:approve.
	EmailConfigured  bool
	SignInApprover   bool
	SecurityReviewed bool
	DashboardURL     string
	// AccessMode is how the operator said this server is reached, and AccessReady that its checks pass.
	AccessMode    string
	AccessReady   bool
	ServerAddress string
	BehindProxy   bool
	ACMEEnabled   bool
	GitConnected  bool
	Apps          int
	Databases     int
	// RemoteNodes counts joined nodes other than the control plane host.
	RemoteNodes int
	// AgentConnected means a live agent token has been used at least once.
	AgentConnected       bool
	Domains              []DomainTLS
	DNSProviderConnected bool
	BackupTargets        int
	ControlPlaneBackups  int
	VerifiedBackups      int
	Channels             int
	AlertRules           int
	Users                int
	PendingInvites       int
	AutomaticUpgrades    bool

	// Onboarding is the caller's flow state (store.UserOnboardingState); empty leaves the step out.
	Onboarding string

	// Mode is the stored usage mode; it reorders steps and drops the ones that cannot apply.
	Mode string

	// Unavailable lists steps whose source data could not be read.
	Unavailable map[StepID]bool
	// Overrides holds operator overrides keyed by step id.
	Overrides map[StepID]string
	Hidden    bool
}

// Progress counts done items of a multi-item step.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// Step is one derived checklist entry.
type Step struct {
	ID              StepID    `json:"id"`
	Title           string    `json:"title"`
	State           State     `json:"state"`
	Optional        bool      `json:"optional"`
	EstimateMinutes int       `json:"estimate_minutes"`
	Href            string    `json:"href"`
	BlockedBy       []StepID  `json:"blocked_by,omitempty"`
	Reason          string    `json:"reason,omitempty"`
	Progress        *Progress `json:"progress,omitempty"`
	Manual          bool      `json:"manual,omitempty"`
}

// Guide is the derived checklist.
type Guide struct {
	Steps         []Step `json:"steps"`
	ReadyPercent  int    `json:"ready_percent"`
	Done          int    `json:"done"`
	Total         int    `json:"total"`
	NextStep      StepID `json:"next_step,omitempty"`
	Complete      bool   `json:"complete"`
	Hidden        bool   `json:"hidden"`
	ServerAddress string `json:"server_address,omitempty"`
	// Milestone and NextMilestone track first-app progress for the UI.
	Milestone     Milestone `json:"milestone,omitempty"`
	NextMilestone Milestone `json:"next_milestone,omitempty"`
}

type stepMeta struct {
	id       StepID
	title    string
	optional bool
	minutes  int
	href     string
	needs    []StepID
}

var catalog = []stepMeta{
	{id: StepFirstApp, title: "Deploy your first app", minutes: 5, href: "/apps/new"},
	{id: StepAccess, title: "Choose how this server is reached", minutes: 5, href: "/domains#access"},
	{id: StepFirstDatabase, title: "Create your first database", optional: true, minutes: 3, href: "/databases?create=1"},
	{id: StepConnectAgent, title: "Connect an AI agent", optional: true, minutes: 3, href: "/settings/agents#connect"},
	{id: StepConnectNode, title: "Connect a second server", optional: true, minutes: 5, href: "/nodes?add=1"},
	{id: StepAppDomain, title: "Put the app on your domain", minutes: 4, href: "/domains?add=1", needs: []StepID{StepFirstApp, StepAccess}},
	{id: StepTLS, title: "Get a valid TLS certificate", minutes: 2, href: "/domains/certificates", needs: []StepID{StepAppDomain}},
	{id: StepPublicAddress, title: "Set the public dashboard address", minutes: 3, href: "/settings/platform/addresses#dashboard-url", needs: []StepID{StepAccess}},
	{id: StepGitProvider, title: "Connect a Git provider", optional: true, minutes: 3, href: "/settings/github-app"},
	{id: StepDNS, title: "Connect a DNS provider or proxy", optional: true, minutes: 3, href: "/settings/platform/dns-providers", needs: []StepID{StepAccess}},
	{id: StepSecureAdmin, title: "Secure the admin account", minutes: 2, href: "/settings/account#two-factor"},
	{id: StepSignInRecovery, title: "Set up a way back in", minutes: 3, href: "/settings/security#account-recovery"},
	{id: StepSecurityReview, title: "Review your security defaults", minutes: 2, href: "/get-started#runtime-settings-review"},
	{id: StepBackupTarget, title: "Add a backup target", minutes: 4, href: "/settings/backup-targets"},
	{id: StepFirstBackup, title: "Take the first backup", minutes: 2, href: "/settings/control-plane-backup", needs: []StepID{StepBackupTarget}},
	{id: StepVerifiedBackup, title: "Verify a restore", minutes: 3, href: "/settings/control-plane-backup", needs: []StepID{StepFirstBackup}},
	{id: StepNotifications, title: "Add a notification channel and alert rule", minutes: 4, href: "/settings/notification-channels"},
	{id: StepTeammate, title: "Invite a teammate", optional: true, minutes: 2, href: "/settings/users?invite=1"},
	{id: StepUpgrades, title: "Choose an upgrade policy", optional: true, minutes: 2, href: "/settings/updates#auto-updates"},
	{id: StepOnboarding, title: "Complete onboarding", optional: true, minutes: 3, href: "/welcome?again=1"},
}

// StepIDs returns every step id in presentation order.
func StepIDs() []StepID {
	out := make([]StepID, len(catalog))
	for i, m := range catalog {
		out[i] = m.id
	}
	return out
}

// ValidStep reports whether id names a known step.
func ValidStep(id string) bool {
	for _, m := range catalog {
		if string(m.id) == id {
			return true
		}
	}
	return false
}

type verdict struct {
	state    State
	reason   string
	progress *Progress
}

func derive(id StepID, in Input) verdict {
	switch id {
	case StepSecureAdmin:
		return flag(in.SecuredAdmin)
	case StepSignInRecovery:
		return flag(in.EmailConfigured || in.SignInApprover)
	case StepSecurityReview:
		return flag(in.SecurityReviewed)
	case StepPublicAddress:
		switch {
		case strings.HasPrefix(in.DashboardURL, "https://"):
			return verdict{state: StateDone}
		case in.DashboardURL != "":
			return verdict{state: StateInProgress, reason: ReasonHTTPOnly}
		}
		return verdict{state: StateTodo}
	case StepGitProvider:
		return flag(in.GitConnected)
	case StepConnectNode:
		return flag(in.RemoteNodes > 0)
	case StepFirstApp:
		return flag(in.Apps > 0)
	case StepFirstDatabase:
		return flag(in.Databases > 0)
	case StepConnectAgent:
		return flag(in.AgentConnected)
	case StepAccess:
		switch {
		case in.AccessReady:
			return verdict{state: StateDone}
		case in.AccessMode != "":
			return verdict{state: StateInProgress, reason: ReasonAccess}
		}
		return verdict{state: StateTodo}
	case StepAppDomain:
		return flag(len(in.Domains) > 0)
	case StepDNS:
		if in.DNSProviderConnected {
			return verdict{state: StateDone}
		}
		if in.BehindProxy {
			return verdict{state: StateDone, reason: ReasonProxyMode}
		}
		return verdict{state: StateTodo}
	case StepTLS:
		return deriveTLS(in)
	case StepBackupTarget:
		return flag(in.BackupTargets > 0)
	case StepFirstBackup:
		return flag(in.ControlPlaneBackups > 0)
	case StepVerifiedBackup:
		return flag(in.VerifiedBackups > 0)
	case StepNotifications:
		switch {
		case in.Channels > 0 && in.AlertRules > 0:
			return verdict{state: StateDone}
		case in.Channels > 0:
			return verdict{state: StateInProgress, reason: ReasonNoRules}
		}
		return verdict{state: StateTodo}
	case StepTeammate:
		return flag(in.Users > 1 || in.PendingInvites > 0)
	case StepUpgrades:
		return flag(in.AutomaticUpgrades)
	case StepOnboarding:
		return deriveOnboarding(in.Onboarding)
	}
	return verdict{state: StateTodo}
}

// deriveOnboarding counts "later" and "dismiss" as skipped, so the step never stays pending.
func deriveOnboarding(state string) verdict {
	switch state {
	case "completed":
		return verdict{state: StateDone}
	case "dismissed", "snoozed":
		return verdict{state: StateSkipped}
	case "in_progress":
		return verdict{state: StateInProgress}
	}
	return verdict{state: StateTodo}
}

func deriveTLS(in Input) verdict {
	if in.BehindProxy {
		return verdict{state: StateNotApplicable, reason: ReasonTLSUpstream}
	}
	if len(in.Domains) == 0 {
		return verdict{state: StateTodo}
	}
	healthy := 0
	for _, d := range in.Domains {
		if d.CertHealthy {
			healthy++
		}
	}
	p := &Progress{Done: healthy, Total: len(in.Domains)}
	switch {
	case healthy == len(in.Domains):
		return verdict{state: StateDone, progress: p}
	case !in.ACMEEnabled:
		return verdict{state: StateTodo, reason: ReasonACMEOff, progress: p}
	}
	return verdict{state: StateInProgress, reason: ReasonCertsPending, progress: p}
}

func flag(done bool) verdict {
	if done {
		return verdict{state: StateDone}
	}
	return verdict{state: StateTodo}
}

func resolved(s State) bool {
	return s == StateDone || s == StateSkipped || s == StateNotApplicable
}

// Derive computes the guide. Derived "done" always wins over an override, so
// a skipped step that later completes shows as done.
func Derive(in Input) Guide {
	steps := make([]Step, 0, len(catalog))
	byID := make(map[StepID]State, len(catalog))
	for _, m := range catalog {
		if m.id == StepOnboarding && in.Onboarding == "" {
			continue
		}
		v := derive(m.id, in)
		step := Step{
			ID: m.id, Title: m.title, Optional: m.optional,
			EstimateMinutes: m.minutes, Href: m.href,
			State: v.state, Reason: v.reason, Progress: v.progress,
		}
		if in.Unavailable[m.id] {
			step.State, step.Reason, step.Progress = StateNotApplicable, ReasonUnavailable, nil
		}
		if outsideMode(in.Mode, m.id) && step.State != StateDone {
			step.State, step.Reason, step.Progress = StateNotApplicable, "", nil
		}
		if m.id != StepOnboarding && step.State != StateDone && step.State != StateNotApplicable {
			switch in.Overrides[m.id] {
			case OverrideDone:
				step.State, step.Reason, step.Manual = StateDone, ReasonManual, true
			case OverrideSkipped:
				step.State = StateSkipped
			}
		}
		byID[m.id] = step.State
		steps = append(steps, step)
	}
	needs := make(map[StepID][]StepID, len(catalog))
	for _, m := range catalog {
		needs[m.id] = m.needs
	}
	for i := range steps {
		for _, dep := range needs[steps[i].ID] {
			// The access choice is a prerequisite that can be skipped.
			skipped := dep == StepAccess && byID[dep] == StateSkipped
			if !skipped && byID[dep] != StateDone && byID[dep] != StateNotApplicable {
				steps[i].BlockedBy = append(steps[i].BlockedBy, dep)
			}
		}
	}
	return summarize(orderForMode(steps, in.Mode), in)
}

func summarize(steps []Step, in Input) Guide {
	g := Guide{Steps: steps, Hidden: in.Hidden, ServerAddress: in.ServerAddress, Complete: true}
	reqDone, reqTotal := 0, 0
	for _, s := range steps {
		if s.State == StateNotApplicable {
			continue
		}
		g.Total++
		if s.State == StateDone {
			g.Done++
		}
		if !s.Optional {
			reqTotal++
			if s.State == StateDone {
				reqDone++
			}
		}
		if !resolved(s.State) {
			g.Complete = false
		}
	}
	if reqTotal > 0 {
		g.ReadyPercent = reqDone * 100 / reqTotal
	} else {
		g.ReadyPercent = 100
	}
	g.NextStep = nextStep(steps)
	g.Milestone, g.NextMilestone = FirstAppMilestone(g)
	return g
}

// nextStep prefers an unblocked required step, then an unblocked optional one.
func nextStep(steps []Step) StepID {
	for _, wantOptional := range []bool{false, true} {
		for _, s := range steps {
			if s.Optional != wantOptional || resolved(s.State) || len(s.BlockedBy) > 0 {
				continue
			}
			return s.ID
		}
	}
	return ""
}
