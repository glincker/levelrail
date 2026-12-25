package apiclient

import (
	"context"
	"net/url"
	"strconv"

	"github.com/glincker/levelrail/internal/edgefw"
)

// AppReachDomain is one domain on the reach card.
type AppReachDomain struct {
	Domain       string   `json:"domain"`
	Automatic    bool     `json:"automatic"`
	Reach        string   `json:"reach"`
	Allowed      []string `json:"allowed"`
	OtherAllowed int      `json:"other_allowed,omitempty"`
	OpenPaths    []string `json:"open_paths"`
	CustomRules  bool     `json:"custom_rules,omitempty"`
	SignIn       bool     `json:"sign_in"`
	Wildcard     bool     `json:"wildcard,omitempty"`
}

// AppReachPort is one published host port; most skip the web firewall and the sign-in.
type AppReachPort struct {
	Port          int      `json:"port"`
	Protocol      string   `json:"protocol"`
	Kind          string   `json:"kind"`
	Reach         string   `json:"reach"`
	Allowed       []string `json:"allowed"`
	SkipsFirewall bool     `json:"skips_firewall"`
	Reason        string   `json:"reason,omitempty"`
}

// AppReachPreset is the access setup in force.
type AppReachPreset struct {
	Preset    string   `json:"preset"`
	Addresses []string `json:"addresses"`
	OpenPaths []string `json:"open_paths"`
	SignIn    bool     `json:"sign_in"`
}

// AppReach is GET /api/v1/apps/{name}/reach.
type AppReach struct {
	App             string           `json:"app"`
	Reach           string           `json:"reach"`
	Current         AppReachPreset   `json:"current"`
	Domains         []AppReachDomain `json:"domains"`
	Ports           []AppReachPort   `json:"ports"`
	LocalInstance   bool             `json:"local_instance"`
	BehindNAT       bool             `json:"behind_nat"`
	ClientAddresses string           `json:"client_addresses"`
	CallerAddress   string           `json:"caller_address,omitempty"`
}

// AppReachRequest asks for a preset plan.
type AppReachRequest struct {
	Preset      string   `json:"preset"`
	Addresses   []string `json:"addresses,omitempty"`
	OpenPaths   []string `json:"open_paths,omitempty"`
	AllowCaller *bool    `json:"allow_caller,omitempty"`
	SignIn      *bool    `json:"sign_in,omitempty"`
}

// AppReachStep is one call that applies part of a plan.
type AppReachStep struct {
	Kind     string                  `json:"kind"`
	Rule     *edgefw.Rule            `json:"rule,omitempty"`
	RuleID   string                  `json:"rule_id,omitempty"`
	RuleName string                  `json:"rule_name,omitempty"`
	SignIn   *SetAppLoginGateRequest `json:"sign_in,omitempty"`
}

// AppReachPlan is GET /api/v1/apps/{name}/reach/plan.
type AppReachPlan struct {
	App         string           `json:"app"`
	Preset      string           `json:"preset"`
	Blocked     string           `json:"blocked,omitempty"`
	Unchanged   bool             `json:"unchanged"`
	Before      []AppReachDomain `json:"before"`
	After       []AppReachDomain `json:"after"`
	Allowed     []string         `json:"allowed"`
	Caller      string           `json:"caller_address,omitempty"`
	CallerAdded bool             `json:"caller_added"`
	Warnings    []string         `json:"warnings"`
	Ports       []AppReachPort   `json:"ports"`
	Steps       []AppReachStep   `json:"steps"`
	Undo        AppReachRequest  `json:"undo"`
}

// FirewallProtection is GET /api/v1/firewall/protection.
type FirewallProtection struct {
	OS            string `json:"os"`
	InContainer   bool   `json:"in_container"`
	LocalInstance bool   `json:"local_instance"`
	ManagedVM     bool   `json:"managed_vm"`
	RulesEnabled  int    `json:"rules_enabled"`
	BotProtection bool   `json:"bot_protection"`
	AutoBans      bool   `json:"auto_bans"`
	AttackMode    bool   `json:"attack_mode"`
	HostFirewall  struct {
		Supported bool   `json:"supported"`
		Backend   string `json:"backend,omitempty"`
		Active    bool   `json:"active"`
		Managed   bool   `json:"managed"`
	} `json:"host_firewall"`
	ClientAddresses string `json:"client_addresses"`
	OpenPorts       int    `json:"open_ports"`
}

// GetAppReach reads who can reach an app.
func (c *Client) GetAppReach(ctx context.Context, name string) (AppReach, error) {
	return getJSON[AppReach](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/reach")
}

// PlanAppReach returns the calls that apply a preset; it changes nothing.
func (c *Client) PlanAppReach(ctx context.Context, name string, req AppReachRequest) (AppReachPlan, error) {
	q := url.Values{"preset": {req.Preset}, "address": req.Addresses, "open_path": req.OpenPaths}
	if req.AllowCaller != nil {
		q.Set("allow_caller", strconv.FormatBool(*req.AllowCaller))
	}
	if req.SignIn != nil {
		q.Set("sign_in", strconv.FormatBool(*req.SignIn))
	}
	return getJSON[AppReachPlan](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/reach/plan?"+q.Encode())
}

// GetFirewallProtection reads what guards this install.
func (c *Client) GetFirewallProtection(ctx context.Context) (FirewallProtection, error) {
	return getJSON[FirewallProtection](ctx, c, "/api/v1/firewall/protection")
}
