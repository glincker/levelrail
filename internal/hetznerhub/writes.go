package hetznerhub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Server actions the hub runs on an operator's explicit request.
const (
	ActionPowerOn  = "poweron"
	ActionShutdown = "shutdown"
	ActionReboot   = "reboot"
)

// ErrInvalidRequest means the request cannot be a valid Hetzner write; the text names the field.
var ErrInvalidRequest = errors.New("invalid hetzner request")

// ValidServerAction reports whether verb is a server action the hub runs.
func ValidServerAction(verb string) bool {
	// ref: 2726e5463db5
	return verb == ActionPowerOn || verb == ActionShutdown || verb == ActionReboot
}

// ValidID reports whether id is a numeric Hetzner object id, so it is safe inside a path.
func ValidID(id string) bool {
	if id == "" || len(id) > 18 {
		return false
	}
	_, err := strconv.ParseUint(id, 10, 64)
	return err == nil
}

// ActionError is the failure Hetzner attaches to a finished action.
type ActionError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Action is one Hetzner action: poll it with GetAction, the request path never waits.
type Action struct {
	ID       string       `json:"id"`
	Command  string       `json:"command"`
	Status   string       `json:"status"`
	Progress int          `json:"progress"`
	Started  string       `json:"started"`
	Finished string       `json:"finished"`
	Error    *ActionError `json:"error,omitempty"`
}

type actionRow struct {
	ID       int64        `json:"id"`
	Command  string       `json:"command"`
	Status   string       `json:"status"`
	Progress int          `json:"progress"`
	Started  string       `json:"started"`
	Finished *string      `json:"finished"`
	Error    *ActionError `json:"error"`
}

func (r actionRow) action() Action {
	a := Action{ID: strconv.FormatInt(r.ID, 10), Command: r.Command, Status: r.Status, Progress: r.Progress, Started: r.Started, Error: r.Error}
	if r.Finished != nil {
		a.Finished = *r.Finished
	}
	return a
}

// FirewallRule is one rule of a firewall; the replace call sends the whole list.
type FirewallRule struct {
	Direction      string   `json:"direction"`
	Protocol       string   `json:"protocol"`
	Port           string   `json:"port,omitempty"`
	SourceIPs      []string `json:"source_ips"`
	DestinationIPs []string `json:"destination_ips"`
	Description    string   `json:"description,omitempty"`
}

// Firewall is the current state of one firewall, read before a rules change.
type Firewall struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Rules     []FirewallRule `json:"rules"`
	AppliedTo int            `json:"applied_to"`
}

func (c *Client) write(ctx context.Context, method, path string, body any) ([]byte, error) {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("hetznerhub: encode request: %w", err)
		}
		payload = b
	}
	return c.send(ctx, method, path, nil, payload)
}

func decodeAction(raw []byte) (Action, error) {
	var env struct {
		Action actionRow `json:"action"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Action.ID == 0 {
		return Action{}, &APIError{Status: http.StatusBadGateway, Message: "unreadable answer"}
	}
	return env.Action.action(), nil
}

// ServerAction starts poweron, shutdown (graceful) or reboot and returns the action to poll.
func (c *Client) ServerAction(ctx context.Context, id, verb string) (Action, error) {
	if !ValidID(id) || !ValidServerAction(verb) {
		return Action{}, ErrInvalidRequest
	}
	raw, err := c.write(ctx, http.MethodPost, "/servers/"+id+"/actions/"+verb, nil)
	if err != nil {
		return Action{}, err
	}
	return decodeAction(raw)
}

// DeleteServer deletes one server and returns the action to poll.
func (c *Client) DeleteServer(ctx context.Context, id string) (Action, error) {
	if !ValidID(id) {
		return Action{}, ErrInvalidRequest
	}
	raw, err := c.write(ctx, http.MethodDelete, "/servers/"+id, nil)
	if err != nil {
		return Action{}, err
	}
	return decodeAction(raw)
}

// GetAction reads the status of one action.
func (c *Client) GetAction(ctx context.Context, id string) (Action, error) {
	if !ValidID(id) {
		return Action{}, ErrInvalidRequest
	}
	raw, err := c.get(ctx, "/actions/"+id, nil)
	if err != nil {
		return Action{}, err
	}
	return decodeAction(raw)
}

// SetServerLabels replaces the labels of a server; Hetzner answers the server, not an action.
func (c *Client) SetServerLabels(ctx context.Context, id string, labels map[string]string) (map[string]string, error) {
	if !ValidID(id) {
		return nil, ErrInvalidRequest
	}
	if labels == nil {
		labels = map[string]string{}
	}
	raw, err := c.write(ctx, http.MethodPut, "/servers/"+id, map[string]any{"labels": labels})
	if err != nil {
		return nil, err
	}
	var env struct {
		Server struct {
			Labels map[string]string `json:"labels"`
		} `json:"server"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return nil, &APIError{Status: http.StatusBadGateway, Message: "unreadable answer"}
	}
	if env.Server.Labels == nil {
		env.Server.Labels = map[string]string{}
	}
	return env.Server.Labels, nil
}

// GetServer reads one server live, for the current state of a plan.
func (c *Client) GetServer(ctx context.Context, id string) (Item, error) {
	if !ValidID(id) {
		return Item{}, ErrInvalidRequest
	}
	raw, err := c.get(ctx, "/servers/"+id, nil)
	if err != nil {
		return Item{}, err
	}
	var env struct {
		Server serverRow `json:"server"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Server.ID == 0 {
		return Item{}, &APIError{Status: http.StatusBadGateway, Message: "unreadable answer"}
	}
	return env.Server.toItem(), nil
}

// GetFirewall reads one firewall with its rules live.
func (c *Client) GetFirewall(ctx context.Context, id string) (Firewall, error) {
	if !ValidID(id) {
		return Firewall{}, ErrInvalidRequest
	}
	raw, err := c.get(ctx, "/firewalls/"+id, nil)
	if err != nil {
		return Firewall{}, err
	}
	var env struct {
		Firewall struct {
			base
			Rules     []FirewallRule `json:"rules"`
			AppliedTo []struct {
				Type string `json:"type"`
			} `json:"applied_to"`
		} `json:"firewall"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Firewall.ID == 0 {
		return Firewall{}, &APIError{Status: http.StatusBadGateway, Message: "unreadable answer"}
	}
	fw := Firewall{ID: strconv.FormatInt(env.Firewall.ID, 10), Name: env.Firewall.Name, Rules: NormalizeRules(env.Firewall.Rules), AppliedTo: len(env.Firewall.AppliedTo)}
	return fw, nil
}

// SetFirewallRules replaces the whole rule list and returns the actions to poll.
func (c *Client) SetFirewallRules(ctx context.Context, id string, rules []FirewallRule) ([]Action, error) {
	if !ValidID(id) {
		return nil, ErrInvalidRequest
	}
	raw, err := c.write(ctx, http.MethodPost, "/firewalls/"+id+"/actions/set_rules", map[string]any{"rules": NormalizeRules(rules)})
	if err != nil {
		return nil, err
	}
	var env struct {
		Actions []actionRow `json:"actions"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return nil, &APIError{Status: http.StatusBadGateway, Message: "unreadable answer"}
	}
	out := make([]Action, 0, len(env.Actions))
	for _, a := range env.Actions {
		out = append(out, a.action())
	}
	return out, nil
}

// NormalizeRules returns the list with nil address lists as [], so it encodes the way Hetzner expects.
func NormalizeRules(rules []FirewallRule) []FirewallRule {
	out := make([]FirewallRule, 0, len(rules))
	for _, r := range rules {
		if r.SourceIPs == nil {
			r.SourceIPs = []string{}
		}
		if r.DestinationIPs == nil {
			r.DestinationIPs = []string{}
		}
		out = append(out, r)
	}
	return out
}

func badRule(i int, msg string) error {
	return fmt.Errorf("%w: rule %d: %s", ErrInvalidRequest, i+1, msg)
}

// ValidateRules checks the shape of a rule list before anything is sent.
func ValidateRules(rules []FirewallRule) error {
	for i, r := range rules {
		if r.Direction != "in" && r.Direction != "out" {
			return badRule(i, "direction must be in or out")
		}
		takesPort := r.Protocol == "tcp" || r.Protocol == "udp"
		if !takesPort && r.Protocol != "icmp" && r.Protocol != "esp" && r.Protocol != "gre" {
			return badRule(i, "protocol must be tcp, udp, icmp, esp or gre")
		}
		if takesPort && r.Port == "" {
			return badRule(i, "port is required for "+r.Protocol)
		}
		if !takesPort && r.Port != "" {
			return badRule(i, "port is only for tcp and udp")
		}
		ips := r.SourceIPs
		if r.Direction == "out" {
			ips = r.DestinationIPs
		}
		if len(ips) == 0 {
			return badRule(i, "an address list is required")
		}
		for _, cidr := range append(slices.Clone(r.SourceIPs), r.DestinationIPs...) {
			if _, _, err := net.ParseCIDR(cidr); err != nil {
				return badRule(i, fmt.Sprintf("%q is not a CIDR", cidr))
			}
		}
	}
	return nil
}

func ruleKey(r FirewallRule) string {
	src, dst := slices.Clone(r.SourceIPs), slices.Clone(r.DestinationIPs)
	slices.Sort(src)
	slices.Sort(dst)
	return strings.Join([]string{r.Direction, r.Protocol, r.Port, strings.Join(src, ","), strings.Join(dst, ",")}, "|")
}

// RulesRemoved counts the current rules the new list drops; a changed rule counts as dropped.
func RulesRemoved(current, next []FirewallRule) int {
	keep := map[string]bool{}
	for _, r := range next {
		keep[ruleKey(r)] = true
	}
	n := 0
	for _, r := range current {
		if !keep[ruleKey(r)] {
			n++
		}
	}
	return n
}

// Service wrappers: each resolves the stored token first.

// ServerAction runs a server action with the stored token.
func (s *Service) ServerAction(ctx context.Context, id, verb string) (Action, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Action{}, err
	}
	return c.ServerAction(ctx, id, verb)
}

// DeleteServer deletes a server with the stored token.
func (s *Service) DeleteServer(ctx context.Context, id string) (Action, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Action{}, err
	}
	return c.DeleteServer(ctx, id)
}

// GetAction reads an action with the stored token.
func (s *Service) GetAction(ctx context.Context, id string) (Action, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Action{}, err
	}
	return c.GetAction(ctx, id)
}

// SetServerLabels replaces server labels with the stored token.
func (s *Service) SetServerLabels(ctx context.Context, id string, labels map[string]string) (map[string]string, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return nil, err
	}
	return c.SetServerLabels(ctx, id, labels)
}

// GetServer reads a server live with the stored token.
func (s *Service) GetServer(ctx context.Context, id string) (Item, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Item{}, err
	}
	return c.GetServer(ctx, id)
}

// GetFirewall reads a firewall live with the stored token.
func (s *Service) GetFirewall(ctx context.Context, id string) (Firewall, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Firewall{}, err
	}
	return c.GetFirewall(ctx, id)
}

// SetFirewallRules replaces a firewall rule list with the stored token.
func (s *Service) SetFirewallRules(ctx context.Context, id string, rules []FirewallRule) ([]Action, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return nil, err
	}
	return c.SetFirewallRules(ctx, id, rules)
}

func (s *Service) stored(ctx context.Context) (*Client, error) {
	token, err := s.token(ctx)
	if err != nil {
		return nil, err
	}
	return s.client(token), nil
}
