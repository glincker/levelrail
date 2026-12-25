// Package domainmove describes a move of every app host from one domain to another.
package domainmove

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/hostrewrite"
)

// Reasons a host or an app is left out of a move, or stops in the middle of it.
const (
	ReasonComposeStack   = "compose_stack"
	ReasonEnvDomains     = "environment_domains"
	ReasonStopped        = "stopped"
	ReasonLocked         = "locked"
	ReasonFrozen         = "frozen"
	ReasonPendingChanges = "pending_changes"
	ReasonNoRights       = "no_rights"
	ReasonNoReleaseInfo  = "no_release_record"
	ReasonNoPort         = "no_port"
	ReasonWildcard       = "wildcard"
	ReasonControlPlane   = "control_plane"
	ReasonNewTaken       = "new_host_taken"
	ReasonNewDiffers     = "new_host_settings_differ"
	ReasonRedirect       = "old_host_redirects"
	ReasonProviderAccess = "provider_access_rule"
	ReasonTunnel         = "tunnel_route"
	ReasonSecretCopy     = "password_cannot_be_copied"
	ReasonOldInSettings  = "settings_name_old_domain"
	ReasonProtectedEnv   = "protected_environment"
	ReasonFirewallRule   = "firewall_rule"
	ReasonFirewallState  = "firewall_not_ready"
	ReasonNoKey          = "no_secrets_key"

	ReasonChanged      = "changed_since_plan"
	ReasonNotServing   = "not_serving"
	ReasonProxied      = "answers_through_proxy"
	ReasonAnswerDiffer = "answers_differently"
	ReasonUnhealthy    = "not_healthy"
	ReasonRequest      = "request_refused"
	ReasonHeld         = "redirect_held"
	ReasonInterrupted  = "interrupted"
	ReasonSignIn       = "sign_in_expired"
	ReasonOldGone      = "old_host_gone"
)

// DNS states of a new host, and who can create its record.
const (
	DNSReady     = "ready"
	DNSMissing   = "missing"
	DNSElsewhere = "elsewhere"

	RecordByServer   = "levelrail"
	RecordByOperator = "you"
)

// Move statuses.
const (
	StatusRunning     = "running"
	StatusDone        = "done"
	StatusAttention   = "needs_attention"
	StatusInterrupted = "interrupted"
	StatusUndoing     = "undoing"
	StatusUndone      = "undone"
)

// Step states of hosts and apps.
const (
	StatePending = "pending"
	StateBlocked = "blocked"
	StateFailed  = "failed"
	StateWaiting = "waiting"
	StateAdded   = "added"
	StateServed  = "served"
	StateKept    = "served_old_kept"
	// StateSaved is an app whose old values are saved again but not released yet.
	StateSaved     = "saved"
	StateDone      = "done"
	StateUnchanged = "unchanged"
	StateUndone    = "undone"
)

// HostPlan is one host that would move.
type HostPlan struct {
	App       string   `json:"app"`
	Old       string   `json:"old_host"`
	New       string   `json:"new_host"`
	DNS       string   `json:"dns,omitempty"`
	RecordBy  string   `json:"record_by,omitempty"`
	Addresses []string `json:"record_addresses,omitempty"`
	Copies    []string `json:"settings_copied"`
	NotCopied []string `json:"settings_not_copied"`
	Blockers  []string `json:"blockers"`
	// Fingerprint covers the protection the operator was shown. It stays on the server.
	Fingerprint string `json:"settings_fingerprint,omitempty"`
	Reach       string `json:"reach_pinned,omitempty"`
}

// AppPlan is one app whose variables change or whose host moves. It carries names, never values.
type AppPlan struct {
	App       string   `json:"app"`
	Variables []string `json:"variables"`
	Refs      []string `json:"references"`
	Restart   bool     `json:"restart"`
	Emails    []string `json:"email_addresses_not_changed"`
	Unchecked []string `json:"secrets_not_checked"`
	Blockers  []string `json:"blockers"`
	// ValuesHash covers the old values the operator confirmed. It stays on the server.
	ValuesHash string `json:"values_hash,omitempty"`
}

// Plan is everything a move would do. Apps the caller cannot see are counted, not named.
type Plan struct {
	From        string     `json:"from"`
	To          string     `json:"to"`
	Hosts       []HostPlan `json:"hosts"`
	Apps        []AppPlan  `json:"apps"`
	Hidden      int        `json:"hidden_apps"`
	MailDomains []string   `json:"mail_domains_not_changed"`
	Hash        string     `json:"plan_hash"`
}

// HostState is a planned host and how far it got.
type HostState struct {
	HostPlan
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Added means this move attached the new host, so undo may take it off.
	Added      bool `json:"added_by_move"`
	Redirected bool `json:"redirected"`
}

// AppState is a planned app and how far it got.
type AppState struct {
	AppPlan
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Move is one stored move as callers see it.
type Move struct {
	ID     string `json:"id"`
	From   string `json:"from"`
	To     string `json:"to"`
	Status string `json:"status"`
	// Undoing is set once an undo is accepted: from then on the move only goes back.
	Undoing   bool        `json:"undoing"`
	Reason    string      `json:"reason,omitempty"`
	Hosts     []HostState `json:"hosts"`
	Apps      []AppState  `json:"apps"`
	Hidden    int         `json:"hidden_apps"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

// Write is what the move saved in one app. It is stored sealed, apart from the record.
type Write struct {
	Before map[string]string
	After  map[string]string
}

// Record is the stored form of a move.
type Record struct {
	Move Move `json:"move"`
	// Wrote names the apps whose variables the move changed and has not put back.
	Wrote        map[string]bool `json:"wrote"`
	AllowProxied bool            `json:"allow_proxied"`
	Selected     []string        `json:"selected_apps,omitempty"`
}

// PlanRequest asks what moving from one domain to another would do.
type PlanRequest struct {
	From string   `json:"from"`
	To   string   `json:"to"`
	Apps []string `json:"apps,omitempty"`
}

// StartRequest starts the move that was shown.
type StartRequest struct {
	From         string   `json:"from"`
	To           string   `json:"to"`
	Apps         []string `json:"apps,omitempty"`
	PlanHash     string   `json:"plan_hash"`
	AllowProxied bool     `json:"allow_proxied,omitempty"`
}

// List is the newest moves first.
type List struct {
	Moves []Move `json:"moves"`
}

var errDomains = errors.New("from and to must be two different domain names, without wildcards, and neither inside the other")

// Normalize lower cases a domain and drops the trailing dot.
func Normalize(domain string) string {
	// ref: c81294b4e8e3
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
}

// Validate refuses a pair a host could map twice through.
func Validate(from, to string) error {
	if !strings.Contains(from, ".") || !strings.Contains(to, ".") || strings.Contains(from+to, "*") || under(from, to) || under(to, from) {
		return errDomains
	}
	return nil
}

func under(host, domain string) bool { return host == domain || strings.HasSuffix(host, "."+domain) }

// MapHost gives the new name of a host under from, matching whole labels only.
func MapHost(host, from, to string) (string, bool) {
	h := Normalize(host)
	if !under(h, from) {
		return "", false
	}
	return strings.TrimSuffix(h, from) + to, true
}

// Pair is one host and its new name.
type Pair struct{ Old, New string }

// Rewrite applies every pair to one variable value and returns the hosts it replaced.
func Rewrite(value string, pairs []Pair) (out string, replaced []string, email bool) {
	sorted := slices.Clone(pairs)
	slices.SortFunc(sorted, func(a, b Pair) int { return len(b.Old) - len(a.Old) })
	out = value
	for _, p := range sorted {
		next, n, mail := hostrewrite.Replace(out, p.Old, p.New)
		out, email = next, email || mail
		if n > 0 {
			replaced = append(replaced, p.Old)
		}
	}
	return out, replaced, email
}

// Digest is a stable hash of any JSON value under key, so nobody without the key can test a guess.
func Digest(key []byte, v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))
}

// HashPlan binds a confirmation to what was shown. DNS state changes on its own and is left out.
func HashPlan(key []byte, p Plan) string {
	p.Hash = ""
	p.Hosts = slices.Clone(p.Hosts)
	for i := range p.Hosts {
		p.Hosts[i].DNS, p.Hosts[i].RecordBy, p.Hosts[i].Addresses = "", "", nil
	}
	return Digest(key, p)
}

// Names reports whether any value names host.
func Names(env map[string]string, host string) bool {
	for _, v := range env {
		if _, replaced, _ := Rewrite(v, []Pair{{Old: host}}); len(replaced) > 0 {
			return true
		}
	}
	return false
}

// HoldRedirect reports whether an old host must keep serving: an app that owns or names it is not moved.
func HoldRedirect(h HostState, apps []AppState) bool {
	return slices.ContainsFunc(apps, func(a AppState) bool {
		if a.App != h.App && !slices.Contains(a.Refs, h.Old) {
			return false
		}
		return a.State != StateDone && a.State != StateUnchanged
	})
}

// Finished is the status of a run that has nothing left to try.
func Finished(m Move) string {
	for _, h := range m.Hosts {
		if h.State != StateDone && h.State != StateBlocked {
			return StatusAttention
		}
	}
	for _, a := range m.Apps {
		if a.State != StateDone && a.State != StateUnchanged && a.State != StateBlocked {
			return StatusAttention
		}
	}
	return StatusDone
}
