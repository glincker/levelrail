package dohub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Droplet actions the hub runs on an operator's explicit request.
const (
	ActionPowerOn    = "power_on"
	ActionPowerCycle = "power_cycle"
	ActionReboot     = "reboot"
	ActionShutdown   = "shutdown"
	ActionPowerOff   = "power_off"
	actionSnapshot   = "snapshot"
)

// DigitalOcean's own limits for tag names and record TTLs, kept here so the plan fails before a call.
const (
	maxTagLen    = 255
	minRecordTTL = 30
	maxRecordTTL = 2147483647
	maxDomainLen = 253
)

// ErrInvalidRequest means the request cannot be a valid DigitalOcean write; the text names the field.
var ErrInvalidRequest = errors.New("invalid digitalocean request")

// ErrPartialTags wraps a tag apply error raised after at least one droplet tag call landed.
var ErrPartialTags = errors.New("digitalocean tag change stopped partway")

var tagPattern = regexp.MustCompile(`^[A-Za-z0-9:_-]+$`)

// ValidDropletAction reports whether verb is a power action the hub runs.
func ValidDropletAction(verb string) bool {
	// ref: 53d8d9d40451
	return slices.Contains([]string{ActionPowerOn, ActionPowerCycle, ActionReboot, ActionShutdown, ActionPowerOff}, verb)
}

// ValidID reports whether id is a numeric DigitalOcean object id, so it is safe inside a path.
func ValidID(id string) bool {
	if id == "" || len(id) > 18 {
		return false
	}
	_, err := strconv.ParseUint(id, 10, 64)
	return err == nil
}

// ValidDomain reports whether name is a hostname, so it can never be a dot segment that walks to another endpoint.
func ValidDomain(name string) bool {
	return len(name) <= maxDomainLen && domainPattern.MatchString(name)
}

var (
	domainPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
	firewallPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// ValidTag reports whether tag follows DigitalOcean's naming rule.
func ValidTag(tag string) bool { return len(tag) <= maxTagLen && tagPattern.MatchString(tag) }

// NormalizeTags checks every tag and drops repeats, keeping the given order.
func NormalizeTags(tags []string) ([]string, error) {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if !ValidTag(t) {
			return nil, fmt.Errorf("%w: tag %q may hold letters, digits, colon, dash and underscore, up to %d characters", ErrInvalidRequest, t, maxTagLen)
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out, nil
}

// DiffTags returns the tags to add and to remove to turn current into desired.
// DigitalOcean treats tags that differ only in case as one tag, so the diff does too.
func DiffTags(current, desired []string) (add, remove []string) {
	add, remove = []string{}, []string{}
	for _, t := range desired {
		if !ContainsTag(current, t) {
			add = append(add, t)
		}
	}
	for _, t := range current {
		if !ContainsTag(desired, t) {
			remove = append(remove, t)
		}
	}
	return add, remove
}

// ContainsTag reports whether tags holds t, ignoring case the way DigitalOcean does.
func ContainsTag(tags []string, t string) bool {
	return slices.ContainsFunc(tags, func(x string) bool { return strings.EqualFold(x, t) })
}

// Action is one DigitalOcean action: poll it with GetAction, the request path never waits.
type Action struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	Status       string `json:"status"`
	Started      string `json:"started"`
	Completed    string `json:"completed"`
	ResourceID   string `json:"resource_id"`
	ResourceType string `json:"resource_type"`
}

type actionRow struct {
	ID           int64   `json:"id"`
	Type         string  `json:"type"`
	Status       string  `json:"status"`
	StartedAt    string  `json:"started_at"`
	CompletedAt  *string `json:"completed_at"`
	ResourceID   int64   `json:"resource_id"`
	ResourceType string  `json:"resource_type"`
}

func (r actionRow) action() Action {
	a := Action{ID: strconv.FormatInt(r.ID, 10), Type: r.Type, Status: r.Status, Started: r.StartedAt, ResourceType: r.ResourceType}
	if r.ResourceID != 0 {
		a.ResourceID = strconv.FormatInt(r.ResourceID, 10)
	}
	if r.CompletedAt != nil {
		a.Completed = *r.CompletedAt
	}
	return a
}

func badGateway() error {
	return &APIError{Status: http.StatusBadGateway, Message: "unreadable answer"}
}

func (c *Client) write(ctx context.Context, method, path string, body any) ([]byte, error) {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("dohub: encode request: %w", err)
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
		return Action{}, badGateway()
	}
	return env.Action.action(), nil
}

func (c *Client) dropletAction(ctx context.Context, id string, body map[string]string) (Action, error) {
	if !ValidID(id) {
		return Action{}, ErrInvalidRequest
	}
	raw, err := c.write(ctx, http.MethodPost, "/v2/droplets/"+id+"/actions", body)
	if err != nil {
		return Action{}, err
	}
	return decodeAction(raw)
}

// DropletAction starts a power action and returns the action to poll.
func (c *Client) DropletAction(ctx context.Context, id, verb string) (Action, error) {
	if !ValidDropletAction(verb) {
		return Action{}, ErrInvalidRequest
	}
	return c.dropletAction(ctx, id, map[string]string{"type": verb})
}

// SnapshotDroplet starts a snapshot named name and returns the action to poll.
func (c *Client) SnapshotDroplet(ctx context.Context, id, name string) (Action, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > maxTagLen {
		return Action{}, fmt.Errorf("%w: snapshot name is required, up to %d characters", ErrInvalidRequest, maxTagLen)
	}
	return c.dropletAction(ctx, id, map[string]string{"type": actionSnapshot, "name": name})
}

// GetAction reads the status of one action.
func (c *Client) GetAction(ctx context.Context, id string) (Action, error) {
	if !ValidID(id) {
		return Action{}, ErrInvalidRequest
	}
	raw, err := c.get(ctx, "/v2/actions/"+id, nil)
	if err != nil {
		return Action{}, err
	}
	return decodeAction(raw)
}

// GetDroplet reads one droplet live, for the current state of a plan.
func (c *Client) GetDroplet(ctx context.Context, id string) (Item, error) {
	if !ValidID(id) {
		return Item{}, ErrInvalidRequest
	}
	raw, err := c.get(ctx, "/v2/droplets/"+id, nil)
	if err != nil {
		return Item{}, err
	}
	var env struct {
		Droplet dropletRow `json:"droplet"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Droplet.ID == 0 {
		return Item{}, badGateway()
	}
	return env.Droplet.item(), nil
}

// ApplyDropletTags adds and removes tags on one droplet. Tags are account wide, so a new one is created first.
func (c *Client) ApplyDropletTags(ctx context.Context, id string, add, remove []string) error {
	if !ValidID(id) {
		return ErrInvalidRequest
	}
	for _, t := range append(slices.Clone(add), remove...) {
		if !ValidTag(t) {
			return ErrInvalidRequest
		}
	}
	res := map[string]any{"resources": []map[string]string{{"resource_id": id, "resource_type": "droplet"}}}
	done := 0
	fail := func(err error) error {
		if done > 0 {
			return fmt.Errorf("%w: %w", ErrPartialTags, err)
		}
		return err
	}
	for _, t := range add {
		if _, err := c.write(ctx, http.MethodPost, "/v2/tags", map[string]string{"name": t}); err != nil && !tagExists(err) {
			return fail(err)
		}
		if _, err := c.write(ctx, http.MethodPost, "/v2/tags/"+url.PathEscape(t)+"/resources", res); err != nil {
			return fail(err)
		}
		done++
	}
	for _, t := range remove {
		if _, err := c.write(ctx, http.MethodDelete, "/v2/tags/"+url.PathEscape(t)+"/resources", res); err != nil {
			return fail(err)
		}
		done++
	}
	return nil
}

func tagExists(err error) bool {
	var api *APIError
	return errors.As(err, &api) && (api.Status == http.StatusUnprocessableEntity || api.Status == http.StatusConflict)
}

// RuleTarget names who a firewall rule matches; at least one list must be set.
type RuleTarget struct {
	Addresses        []string `json:"addresses,omitempty"`
	DropletIDs       []int64  `json:"droplet_ids,omitempty"`
	LoadBalancerUIDs []string `json:"load_balancer_uids,omitempty"`
	KubernetesIDs    []string `json:"kubernetes_ids,omitempty"`
	Tags             []string `json:"tags,omitempty"`
}

func (t RuleTarget) empty() bool {
	return len(t.Addresses)+len(t.DropletIDs)+len(t.LoadBalancerUIDs)+len(t.KubernetesIDs)+len(t.Tags) == 0
}

func sorted[T cmp.Ordered](in []T) []T {
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}

func (t *RuleTarget) key() string {
	if t == nil {
		return ""
	}
	raw, _ := json.Marshal(RuleTarget{Addresses: sorted(t.Addresses), DropletIDs: sorted(t.DropletIDs), LoadBalancerUIDs: sorted(t.LoadBalancerUIDs), KubernetesIDs: sorted(t.KubernetesIDs), Tags: sorted(t.Tags)})
	return string(raw)
}

// FirewallRule is one rule; inbound rules use Sources, outbound rules use Destinations.
type FirewallRule struct {
	Protocol     string      `json:"protocol"`
	Ports        string      `json:"ports,omitempty"`
	Sources      *RuleTarget `json:"sources,omitempty"`
	Destinations *RuleTarget `json:"destinations,omitempty"`
}

// Firewall is the current state of one firewall, read before a rules change.
type Firewall struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	InboundRules  []FirewallRule `json:"inbound_rules"`
	OutboundRules []FirewallRule `json:"outbound_rules"`
	DropletIDs    []int64        `json:"droplet_ids"`
	Tags          []string       `json:"tags"`
}

// ruleSet also clears the "0" ports DigitalOcean returns on icmp rules, so a rule read back validates and diffs like the one sent.
func ruleSet(rules []FirewallRule) []FirewallRule {
	if rules == nil {
		return []FirewallRule{}
	}
	for i := range rules {
		if rules[i].Protocol == "icmp" && rules[i].Ports == "0" {
			rules[i].Ports = ""
		}
	}
	return rules
}

func decodeFirewall(raw []byte) (Firewall, error) {
	var env struct {
		Firewall Firewall `json:"firewall"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Firewall.ID == "" {
		return Firewall{}, badGateway()
	}
	fw := env.Firewall
	fw.InboundRules, fw.OutboundRules = ruleSet(fw.InboundRules), ruleSet(fw.OutboundRules)
	if fw.DropletIDs == nil {
		fw.DropletIDs = []int64{}
	}
	if fw.Tags == nil {
		fw.Tags = []string{}
	}
	return fw, nil
}

// GetFirewall reads one firewall with its rules live.
func (c *Client) GetFirewall(ctx context.Context, id string) (Firewall, error) {
	if !firewallPattern.MatchString(id) {
		return Firewall{}, ErrInvalidRequest
	}
	raw, err := c.get(ctx, "/v2/firewalls/"+url.PathEscape(id), nil)
	if err != nil {
		return Firewall{}, err
	}
	return decodeFirewall(raw)
}

// SetFirewallRules puts the firewall back with new rules and every other field as read.
func (c *Client) SetFirewallRules(ctx context.Context, cur Firewall, inbound, outbound []FirewallRule) (Firewall, error) {
	body := map[string]any{
		"name": cur.Name, "droplet_ids": cur.DropletIDs, "tags": cur.Tags,
		"inbound_rules": ruleSet(inbound), "outbound_rules": ruleSet(outbound),
	}
	raw, err := c.write(ctx, http.MethodPut, "/v2/firewalls/"+url.PathEscape(cur.ID), body)
	if err != nil {
		return Firewall{}, err
	}
	return decodeFirewall(raw)
}

func badRule(dir string, i int, msg string) error {
	return fmt.Errorf("%w: %s rule %d: %s", ErrInvalidRequest, dir, i+1, msg)
}

func validAddress(a string) bool {
	if _, _, err := net.ParseCIDR(a); err == nil {
		return true
	}
	return net.ParseIP(a) != nil
}

// ValidateRules checks the shape of one direction's rule list before anything is sent.
func ValidateRules(rules []FirewallRule, inbound bool) error {
	dir := "outbound"
	if inbound {
		dir = "inbound"
	}
	for i, r := range rules {
		takesPort := r.Protocol == "tcp" || r.Protocol == "udp"
		if !takesPort && r.Protocol != "icmp" {
			return badRule(dir, i, "protocol must be tcp, udp or icmp")
		}
		if takesPort && r.Ports == "" {
			return badRule(dir, i, "ports is required for "+r.Protocol+" (a number, a range such as 8000-9000, or 0 for all)")
		}
		if !takesPort && r.Ports != "" && r.Ports != "0" {
			return badRule(dir, i, "ports is only for tcp and udp")
		}
		target, other := r.Sources, r.Destinations
		if !inbound {
			target, other = r.Destinations, r.Sources
		}
		if other != nil {
			return badRule(dir, i, "uses the wrong address field for its direction")
		}
		if target == nil || target.empty() {
			return badRule(dir, i, "a source or destination is required")
		}
		for _, a := range target.Addresses {
			if !validAddress(a) {
				return badRule(dir, i, fmt.Sprintf("%q is not an address or CIDR", a))
			}
		}
	}
	return nil
}

func ruleKey(r FirewallRule) string {
	ports := r.Ports
	if r.Protocol == "icmp" && ports == "0" {
		ports = ""
	}
	return strings.Join([]string{r.Protocol, ports, r.Sources.key(), r.Destinations.key()}, "|")
}

// DiffRules splits two rule lists into rules only in next (added) and only in current (removed).
// A changed rule counts as removed plus added.
func DiffRules(current, next []FirewallRule) (added, removed []FirewallRule) {
	added, removed = []FirewallRule{}, []FirewallRule{}
	have, want := map[string]bool{}, map[string]bool{}
	for _, r := range current {
		have[ruleKey(r)] = true
	}
	for _, r := range next {
		want[ruleKey(r)] = true
	}
	for _, r := range next {
		if !have[ruleKey(r)] {
			added = append(added, r)
		}
	}
	for _, r := range current {
		if !want[ruleKey(r)] {
			removed = append(removed, r)
		}
	}
	return added, removed
}

// Record types the hub writes; SOA cannot be set through the API.
var recordTypes = []string{"A", "AAAA", "CAA", "CNAME", "MX", "NS", "SRV", "TXT"}

// Record is one DNS record of a domain.
type Record struct {
	ID       string `json:"id,omitempty"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Data     string `json:"data"`
	TTL      int    `json:"ttl,omitempty"`
	Priority *int   `json:"priority,omitempty"`
	Port     *int   `json:"port,omitempty"`
	Weight   *int   `json:"weight,omitempty"`
	Flags    *int   `json:"flags,omitempty"`
	Tag      string `json:"tag,omitempty"`
}

type recordRow struct {
	ID int64 `json:"id"`
	Record
}

func (r recordRow) record() Record {
	r.Record.ID = strconv.FormatInt(r.ID, 10)
	return r.Record
}

// MergeRecord fills the fields an update left out from the current record.
func MergeRecord(in, cur Record) Record {
	if in.Type == "" {
		in.Type = cur.Type
	}
	if in.Name == "" {
		in.Name = cur.Name
	}
	if in.Data == "" {
		in.Data = cur.Data
	}
	if in.TTL == 0 {
		in.TTL = cur.TTL
	}
	if in.Tag == "" {
		in.Tag = cur.Tag
	}
	in.Priority, in.Port, in.Weight, in.Flags = cmpPtr(in.Priority, cur.Priority), cmpPtr(in.Port, cur.Port), cmpPtr(in.Weight, cur.Weight), cmpPtr(in.Flags, cur.Flags)
	return in
}

func cmpPtr(a, b *int) *int {
	if a != nil {
		return a
	}
	return b
}

// ValidateRecord checks a record before anything is sent.
func ValidateRecord(r Record) error {
	bad := func(msg string) error { return fmt.Errorf("%w: %s", ErrInvalidRequest, msg) }
	if !slices.Contains(recordTypes, r.Type) {
		return bad("type must be one of " + strings.Join(recordTypes, ", "))
	}
	if strings.TrimSpace(r.Name) == "" {
		return bad("name is required (@ is the apex)")
	}
	if strings.TrimSpace(r.Data) == "" {
		return bad("data is required")
	}
	if r.TTL != 0 && (r.TTL < minRecordTTL || r.TTL > maxRecordTTL) {
		return bad(fmt.Sprintf("ttl must be between %d and %d seconds", minRecordTTL, maxRecordTTL))
	}
	ip := net.ParseIP(r.Data)
	switch r.Type {
	case "A":
		if ip == nil || ip.To4() == nil {
			return bad("data must be an IPv4 address for an A record")
		}
	case "AAAA":
		if ip == nil || ip.To4() != nil {
			return bad("data must be an IPv6 address for an AAAA record")
		}
	case "MX":
		if r.Priority == nil {
			return bad("priority is required for an MX record")
		}
	case "SRV":
		if r.Priority == nil || r.Port == nil || r.Weight == nil {
			return bad("priority, port and weight are required for an SRV record")
		}
	case "CAA":
		if r.Flags == nil || r.Tag == "" {
			return bad("flags and tag are required for a CAA record")
		}
	}
	return nil
}

func recordPath(domain string, id string) string {
	p := "/v2/domains/" + url.PathEscape(domain) + "/records"
	if id != "" {
		p += "/" + url.PathEscape(id)
	}
	return p
}

func decodeRecord(raw []byte) (Record, error) {
	var env struct {
		Record recordRow `json:"domain_record"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Record.ID == 0 {
		return Record{}, badGateway()
	}
	return env.Record.record(), nil
}

// GetRecord reads one record live, for the current state of a plan.
func (c *Client) GetRecord(ctx context.Context, domain, id string) (Record, error) {
	if !ValidDomain(domain) || !ValidID(id) {
		return Record{}, ErrInvalidRequest
	}
	raw, err := c.get(ctx, recordPath(domain, id), nil)
	if err != nil {
		return Record{}, err
	}
	return decodeRecord(raw)
}

// CreateRecord adds a record to a domain.
func (c *Client) CreateRecord(ctx context.Context, domain string, r Record) (Record, error) {
	if !ValidDomain(domain) {
		return Record{}, ErrInvalidRequest
	}
	if err := ValidateRecord(r); err != nil {
		return Record{}, err
	}
	r.ID = ""
	raw, err := c.write(ctx, http.MethodPost, recordPath(domain, ""), r)
	if err != nil {
		return Record{}, err
	}
	return decodeRecord(raw)
}

// UpdateRecord replaces one record with r, which is already merged with the current one.
func (c *Client) UpdateRecord(ctx context.Context, domain, id string, r Record) (Record, error) {
	if !ValidDomain(domain) || !ValidID(id) {
		return Record{}, ErrInvalidRequest
	}
	if err := ValidateRecord(r); err != nil {
		return Record{}, err
	}
	r.ID = ""
	raw, err := c.write(ctx, http.MethodPut, recordPath(domain, id), r)
	if err != nil {
		return Record{}, err
	}
	return decodeRecord(raw)
}

// DeleteRecord removes one record.
func (c *Client) DeleteRecord(ctx context.Context, domain, id string) error {
	if !ValidDomain(domain) || !ValidID(id) {
		return ErrInvalidRequest
	}
	_, err := c.write(ctx, http.MethodDelete, recordPath(domain, id), nil)
	return err
}

// Service wrappers: each resolves the stored token first.

func (s *Service) stored(ctx context.Context) (*Client, error) {
	token, err := s.token(ctx)
	if err != nil {
		return nil, err
	}
	return s.client(token), nil
}

// DropletAction runs a power action with the stored token.
func (s *Service) DropletAction(ctx context.Context, id, verb string) (Action, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Action{}, err
	}
	return c.DropletAction(ctx, id, verb)
}

// SnapshotDroplet starts a snapshot with the stored token.
func (s *Service) SnapshotDroplet(ctx context.Context, id, name string) (Action, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Action{}, err
	}
	return c.SnapshotDroplet(ctx, id, name)
}

// GetAction reads an action with the stored token.
func (s *Service) GetAction(ctx context.Context, id string) (Action, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Action{}, err
	}
	return c.GetAction(ctx, id)
}

// GetDroplet reads a droplet live with the stored token.
func (s *Service) GetDroplet(ctx context.Context, id string) (Item, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Item{}, err
	}
	return c.GetDroplet(ctx, id)
}

// ApplyDropletTags changes the tags of a droplet with the stored token.
func (s *Service) ApplyDropletTags(ctx context.Context, id string, add, remove []string) error {
	c, err := s.stored(ctx)
	if err != nil {
		return err
	}
	return c.ApplyDropletTags(ctx, id, add, remove)
}

// GetFirewall reads a firewall live with the stored token.
func (s *Service) GetFirewall(ctx context.Context, id string) (Firewall, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Firewall{}, err
	}
	return c.GetFirewall(ctx, id)
}

// SetFirewallRules replaces firewall rules with the stored token.
func (s *Service) SetFirewallRules(ctx context.Context, cur Firewall, inbound, outbound []FirewallRule) (Firewall, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Firewall{}, err
	}
	return c.SetFirewallRules(ctx, cur, inbound, outbound)
}

// GetRecord reads a record live with the stored token.
func (s *Service) GetRecord(ctx context.Context, domain, id string) (Record, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Record{}, err
	}
	return c.GetRecord(ctx, domain, id)
}

// CreateRecord adds a record with the stored token.
func (s *Service) CreateRecord(ctx context.Context, domain string, r Record) (Record, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Record{}, err
	}
	return c.CreateRecord(ctx, domain, r)
}

// UpdateRecord replaces a record with the stored token.
func (s *Service) UpdateRecord(ctx context.Context, domain, id string, r Record) (Record, error) {
	c, err := s.stored(ctx)
	if err != nil {
		return Record{}, err
	}
	return c.UpdateRecord(ctx, domain, id, r)
}

// DeleteRecord removes a record with the stored token.
func (s *Service) DeleteRecord(ctx context.Context, domain, id string) error {
	c, err := s.stored(ctx)
	if err != nil {
		return err
	}
	return c.DeleteRecord(ctx, domain, id)
}
