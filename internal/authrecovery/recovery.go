// Package authrecovery decides how well an account is protected against lockout.
// It is pure: callers gather the facts, this package turns them into paths and a level.
package authrecovery

import "strings"

// State is how one recovery path stands.
type State string

// Path states.
const (
	StateOK      State = "ok"
	StateMissing State = "missing"
	StateWarn    State = "warn"
)

// Level is the overall verdict.
type Level string

// Overall levels.
const (
	LevelSafe    Level = "safe"
	LevelAtRisk  Level = "at_risk"
	LevelExposed Level = "exposed"
)

// Scope says whether a path belongs to the account or to the whole instance.
const (
	ScopeAccount  = "account"
	ScopeInstance = "instance"
)

// Path ids.
const (
	PathEmailDelivery   = "email_delivery"
	PathAccountEmail    = "account_email_verified"
	PathLoginCode       = "login_code_enabled"
	PathMFACodes        = "mfa_recovery_codes"
	PathSecondAdmin     = "second_admin"
	PathHostRecovery    = "host_recovery_documented"
	FixSetUpEmail       = "setup_email"
	FixSendTestEmail    = "send_test_email"
	FixAddAccountEmail  = "add_account_email"
	FixEnableLoginCode  = "enable_login_code"
	FixRegenerateCodes  = "regenerate_recovery_codes"
	FixInviteSecondRoot = "invite_second_admin"
)

// Path is one way back into an account and whether it works today.
type Path struct {
	ID    string `json:"id"`
	Scope string `json:"scope"`
	State State  `json:"state"`
	// Fix is a stable id the dashboard maps to a button; empty when nothing is needed.
	Fix string `json:"fix,omitempty"`
}

// HostCommand names one offline recovery command an operator can run on the server.
type HostCommand struct {
	Name  string `json:"name"`
	Usage string `json:"usage"`
}

// HostCommands lists the offline commands; they work with the API down.
func HostCommands() []HostCommand {
	// ref: f38de6a913cd
	return []HostCommand{
		{Name: "recover-admin", Usage: "levelrail recover-admin --username <email> [--password <new>] [--reset-2fa] [--revoke-access]"},
		{Name: "approve-signin", Usage: "levelrail approve-signin <request-id> --match <number>"},
		{Name: "login-link", Usage: "levelrail login-link [--user <email>] [--ttl 5m]"},
		{Name: "access-policy-reset", Usage: "levelrail access-policy-reset --yes"},
		{Name: "security", Usage: "levelrail security reset-approval-policy"},
	}
}

// Inputs are the facts about one account and the instance.
type Inputs struct {
	DeliveryConfigured bool
	DeliveryVerified   bool
	AccountEmailSet    bool
	AccountEmailProven bool
	CodeLogin          bool
	TwoFactor          bool
	CodesRemaining     int
	CodesWarnBelow     int
	OtherAdmin         bool
}

// Evaluate returns every path and the overall level.
func Evaluate(in Inputs) (Level, []Path) {
	paths := []Path{
		deliveryPath(in),
		accountEmailPath(in),
		loginCodePath(in),
	}
	if in.TwoFactor {
		paths = append(paths, mfaPath(in))
	}
	paths = append(paths, secondAdminPath(in), Path{ID: PathHostRecovery, Scope: ScopeInstance, State: StateOK})
	return level(in, paths), paths
}

func deliveryPath(in Inputs) Path {
	p := Path{ID: PathEmailDelivery, Scope: ScopeInstance, State: StateOK}
	switch {
	case !in.DeliveryConfigured:
		p.State, p.Fix = StateMissing, FixSetUpEmail
	case !in.DeliveryVerified:
		p.State, p.Fix = StateWarn, FixSendTestEmail
		// A test send needs an address to go to.
		if !in.AccountEmailSet {
			p.Fix = FixAddAccountEmail
		}
	}
	return p
}

func accountEmailPath(in Inputs) Path {
	p := Path{ID: PathAccountEmail, Scope: ScopeAccount, State: StateOK}
	switch {
	case !in.AccountEmailSet:
		p.State, p.Fix = StateMissing, FixAddAccountEmail
	case !in.AccountEmailProven:
		p.State, p.Fix = StateWarn, FixSendTestEmail
	}
	return p
}

func loginCodePath(in Inputs) Path {
	p := Path{ID: PathLoginCode, Scope: ScopeAccount, State: StateOK}
	if !in.CodeLogin {
		p.State, p.Fix = StateWarn, FixEnableLoginCode
	}
	return p
}

func mfaPath(in Inputs) Path {
	p := Path{ID: PathMFACodes, Scope: ScopeAccount, State: StateOK}
	switch {
	case in.CodesRemaining <= 0:
		p.State, p.Fix = StateMissing, FixRegenerateCodes
	case in.CodesRemaining < in.CodesWarnBelow:
		p.State, p.Fix = StateWarn, FixRegenerateCodes
	}
	return p
}

func secondAdminPath(in Inputs) Path {
	p := Path{ID: PathSecondAdmin, Scope: ScopeInstance, State: StateOK}
	if !in.OtherAdmin {
		p.State, p.Fix = StateMissing, FixInviteSecondRoot
	}
	return p
}

// level: safe needs working email delivery to a known address and no broken account path;
// exposed means no in-app way back at all. A missing second admin alone never lowers a safe level.
func level(in Inputs, paths []Path) Level {
	emailWorks := in.DeliveryConfigured && in.DeliveryVerified && in.AccountEmailSet && in.AccountEmailProven
	if emailWorks {
		for _, p := range paths {
			if p.Scope == ScopeAccount && p.State != StateOK && p.ID != PathLoginCode {
				return LevelAtRisk
			}
		}
		return LevelSafe
	}
	emailMissing := !in.DeliveryConfigured || !in.AccountEmailSet
	otherWay := in.OtherAdmin || (in.TwoFactor && in.CodesRemaining > 0)
	if emailMissing && !otherWay {
		return LevelExposed
	}
	return LevelAtRisk
}

// MaskEmail hides the local part of an address: j***@example.com.
func MaskEmail(addr string) string {
	at := strings.LastIndex(addr, "@")
	if at <= 0 {
		return ""
	}
	r := []rune(addr[:at])
	return string(r[0]) + "***" + addr[at:]
}
