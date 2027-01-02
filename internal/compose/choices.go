package compose

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ErrInvalidPortChoice marks every refused port choice.
var ErrInvalidPortChoice = errors.New("invalid port choice")

// PortMode is what happens to one container port.
type PortMode string

// Port modes. PortModeFile drops a stored choice, so the file decides again.
const (
	PortModeDomain PortMode = "domain"
	PortModeKeep   PortMode = "keep"
	PortModeSkip   PortMode = "skip"
	PortModeFile   PortMode = "file"
)

// PortBindLAN publishes on the server's private network address only.
const PortBindLAN = "lan"

// PortChoice is one answer for a (service, container port, protocol).
type PortChoice struct {
	Service       string   `json:"service"`
	ContainerPort int      `json:"container_port"`
	Protocol      string   `json:"protocol,omitempty"`
	Mode          PortMode `json:"mode"`
	HostPort      int      `json:"host_port,omitempty"`
	Bind          string   `json:"bind,omitempty"`
	Domain        string   `json:"domain,omitempty"`
}

// Exposes reports a port opened beyond this server, which callers must authorize.
func (c PortChoice) Exposes() bool {
	// ref: ee4f71c13063
	return c.Mode == PortModeKeep && c.Bind != "" && c.Bind != spec.PortBindPrivate
}

// ChoiceOptions carries what only the caller knows about the server.
type ChoiceOptions struct {
	// LANAddress is the private address "lan" binds to; empty refuses "lan".
	LANAddress string
}

// ServicePortSuggestion is shown to the user and never applied by itself.
type ServicePortSuggestion struct {
	Service        string       `json:"service"`
	Ports          []PortChoice `json:"ports"`
	UncarriedRules []string     `json:"uncarried_rules,omitempty"`
	AccessControls []string     `json:"access_controls,omitempty"`
}

// ResolvePortChoice fills c's defaults from the file, so a stored choice does not move when the file does.
func (f *File) ResolvePortChoice(c PortChoice) PortChoice {
	ref := refOf(c.ContainerPort, c.Protocol)
	c.Protocol = ref.proto
	if c.Mode == PortModeKeep {
		if c.HostPort == 0 {
			c.HostPort = declaredPorts(f.Services[c.Service])[ref]
		}
		if c.Bind == "" {
			c.Bind = spec.PortBindPrivate
		}
	}
	if d, err := spec.ValidateAppDomain(c.Domain); c.Domain != "" && err == nil {
		c.Domain = d
	}
	return c
}

// portPlan is how one service's ports end up once resolved.
type portPlan struct {
	main      int
	hostPort  int
	bind      string
	published []spec.PublishedPort
}

type portRef struct {
	port  int
	proto string
}

func refOf(port int, proto string) portRef {
	if proto == "" {
		proto = spec.PortProtocolTCP
	}
	return portRef{port: port, proto: proto}
}

// Well known ports that do not speak HTTP, so a domain is never suggested for them.
var nonHTTPPorts = []int{22, 25, 53, 110, 143, 389, 445, 465, 587, 636, 993, 995, 1433, 1883, 3306, 5432, 5672, 6379, 11211, 27017}

// servicePorts is the one place both translations read a service's ports from.
func servicePorts(svc Service) (portPlan, error) {
	if svc.chosen != nil {
		return *svc.chosen, nil
	}
	main, published, err := splitPorts(svc.Ports, svc.PublishedTCP)
	return portPlan{main: main, published: published}, err
}

// declaredPorts maps each port a choice may name to the file's host port.
func declaredPorts(svc Service) map[portRef]int {
	out := map[portRef]int{}
	for _, p := range svc.Ports {
		if p.ContainerPort == 0 {
			continue
		}
		ref := refOf(p.ContainerPort, p.Protocol)
		if out[ref] == 0 {
			out[ref] = p.HostPort
		}
	}
	if port := spec.ParseProxyLabels(svc.Labels).Port; port != 0 {
		ref := refOf(port, "")
		if _, ok := out[ref]; !ok {
			out[ref] = 0
		}
	}
	return out
}

// defaultRouted is the port that is routed when nothing is chosen.
func defaultRouted(svc Service) int {
	for _, p := range svc.Ports {
		if p.Protocol != spec.PortProtocolUDP && !slices.Contains(svc.PublishedTCP, p.ContainerPort) {
			return p.ContainerPort
		}
	}
	return 0
}

// FileExposure is what the file alone asks for one service. A port it cannot use without a choice is left
// out of the routed and published answer but stays in Declared, so its removal is still seen.
func (f *File) FileExposure(key string) store.FileExposure {
	svc := f.Services[key]
	out := store.FileExposure{Domain: f.Domains[key]}
	for ref := range declaredPorts(svc) {
		out.Declared = append(out.Declared, spec.PublishedPort{ContainerPort: ref.port, Protocol: ref.proto})
	}
	slices.SortFunc(out.Declared, func(a, b spec.PublishedPort) int {
		return cmp.Or(cmp.Compare(a.ContainerPort, b.ContainerPort), cmp.Compare(a.Protocol, b.Protocol))
	})
	var kept []Port
	for _, p := range svc.Ports {
		next := append(slices.Clip(kept), p)
		port, published, err := splitPorts(next, listedTCP(next, svc.PublishedTCP))
		if err == nil {
			kept, out.Port, out.PublishedPorts = next, port, published
		}
	}
	return out
}

// listedTCP narrows the published list to the tcp ports present in ports.
func listedTCP(ports []Port, listed []int) []int {
	var out []int
	for _, cp := range listed {
		if slices.ContainsFunc(ports, func(p Port) bool { return p.Protocol != spec.PortProtocolUDP && p.ContainerPort == cp }) {
			out = append(out, cp)
		}
	}
	return out
}

// PartitionPortChoices separates choices whose port the file no longer declares.
func (f *File) PartitionPortChoices(choices []PortChoice) (present, missing []PortChoice) {
	for _, c := range choices {
		svc, ok := f.Services[c.Service]
		if ok {
			_, ok = declaredPorts(svc)[refOf(c.ContainerPort, c.Protocol)]
		}
		if ok {
			present = append(present, c)
		} else {
			missing = append(missing, c)
		}
	}
	return present, missing
}

// ApplyChoices resolves port answers into f, after ApplyProfiles and variable filling (scale
// may use one) and before ResolveMagicVars. f is left untouched when any choice is refused.
func ApplyChoices(f *File, choices []PortChoice, opts ChoiceOptions) error {
	if len(choices) == 0 {
		return nil
	}
	byService, err := indexChoices(f, choices, opts)
	if err != nil {
		return err
	}

	domains := maps.Clone(f.Domains)
	if domains == nil {
		domains = map[string]string{}
	}
	plans := map[string]portPlan{}
	for _, key := range slices.Sorted(maps.Keys(byService)) {
		plan, domain, err := planService(f, key, byService[key], opts)
		if err != nil {
			return fmt.Errorf("service %q: %w", key, err)
		}
		plans[key] = plan
		if domain != "" {
			domains[key] = domain
		}
	}
	if err := checkCollisions(f, plans, domains, byService); err != nil {
		return err
	}

	for key, plan := range plans {
		svc := f.Services[key]
		svc.chosen = &plan
		f.Services[key] = svc
	}
	if len(domains) > 0 {
		f.Domains = domains
	}
	return nil
}

// indexChoices checks each choice on its own and fills the keep defaults.
func indexChoices(f *File, choices []PortChoice, opts ChoiceOptions) (map[string]map[portRef]PortChoice, error) {
	out := map[string]map[portRef]PortChoice{}
	seen := map[string]map[portRef]bool{}
	for _, c := range choices {
		ref := refOf(c.ContainerPort, c.Protocol)
		where := fmt.Sprintf("service %q port %d/%s", c.Service, c.ContainerPort, ref.proto)
		refuse := func(reason string) error {
			return fmt.Errorf("%w: %s: %s", ErrInvalidPortChoice, where, reason)
		}
		svc, ok := f.Services[c.Service]
		if !ok {
			return nil, refuse("the file has no such service")
		}
		fileHost, ok := declaredPorts(svc)[ref]
		if !ok {
			return nil, refuse("the service does not declare this port")
		}
		if seen[c.Service] == nil {
			seen[c.Service] = map[portRef]bool{}
		}
		if seen[c.Service][ref] {
			return nil, refuse("chosen more than once")
		}
		seen[c.Service][ref] = true

		if c.Mode != PortModeKeep && (c.HostPort != 0 || c.Bind != "") {
			return nil, refuse("host_port and bind only apply to mode keep")
		}
		if c.Mode != PortModeDomain && c.Domain != "" {
			return nil, refuse("domain only applies to mode domain")
		}
		switch c.Mode {
		case PortModeFile:
			continue
		case PortModeSkip:
		case PortModeDomain:
			if ref.proto != spec.PortProtocolTCP {
				return nil, refuse("a domain needs a tcp port, keep it or skip it")
			}
			if c.Domain != "" {
				domain, err := spec.ValidateAppDomain(c.Domain)
				if err != nil {
					return nil, refuse(err.Error())
				}
				c.Domain = domain
			}
		case PortModeKeep:
			if c.HostPort == 0 {
				c.HostPort = fileHost
			}
			if c.HostPort < 1 || c.HostPort > 65535 {
				return nil, refuse("set a host port between 1 and 65535")
			}
			switch c.Bind {
			case "":
				c.Bind = spec.PortBindPrivate
			case spec.PortBindPrivate, spec.PortBindPublic:
			case PortBindLAN:
				addr, err := netip.ParseAddr(opts.LANAddress)
				if err != nil || !addr.IsPrivate() {
					return nil, refuse("this server has no private network address to publish on")
				}
			default:
				return nil, refuse(fmt.Sprintf("bind must be %s, %s or %s", spec.PortBindPrivate, PortBindLAN, spec.PortBindPublic))
			}
		default:
			return nil, refuse(fmt.Sprintf("unknown mode %q", c.Mode))
		}
		if out[c.Service] == nil {
			out[c.Service] = map[portRef]PortChoice{}
		}
		out[c.Service][ref] = c
	}
	return out, nil
}

// planService resolves one service that has at least one choice.
func planService(f *File, key string, chosen map[portRef]PortChoice, opts ChoiceOptions) (portPlan, string, error) {
	svc := f.Services[key]
	refs := slices.SortedFunc(maps.Keys(chosen), func(a, b portRef) int {
		if a.port != b.port {
			return a.port - b.port
		}
		return len(a.proto) - len(b.proto)
	})

	plan := portPlan{main: defaultRouted(svc)}
	if chosen[refOf(plan.main, "")].Mode == PortModeSkip {
		// Promoting the next port would route something that was never reachable.
		plan.main = 0
	}
	domain, domainPort := "", 0
	keeps, lan := false, false
	for _, ref := range refs {
		c := chosen[ref]
		switch c.Mode {
		case PortModeDomain:
			if domainPort != 0 {
				return plan, "", fmt.Errorf("%w: ports %d and %d both ask for a domain, keep one of them or skip it", ErrInvalidPortChoice, domainPort, ref.port)
			}
			domainPort, domain, plan.main = ref.port, c.Domain, ref.port
		case PortModeKeep:
			keeps = true
			lan = lan || c.Bind == PortBindLAN
		}
	}
	if keeps {
		if svc.Node != "" {
			return plan, "", fmt.Errorf("%w: ports cannot be kept on a service pinned to another node", ErrInvalidPortChoice)
		}
		counted := svc
		// A variable scale: is filled and checked later; counting it here would answer questions about it.
		if strings.Contains(string(counted.Scale), "$") {
			counted.Scale = ""
		}
		replicas, err := replicasForService(counted, f.InterpVars)
		if err != nil {
			return plan, "", err
		}
		if replicas > 1 {
			return plan, "", fmt.Errorf("%w: %d replicas cannot share one host port", ErrInvalidPortChoice, replicas)
		}
	}
	if main, ok := chosen[refOf(plan.main, "")]; lan && plan.main != 0 && (!ok || main.Bind != PortBindLAN) {
		return plan, "", fmt.Errorf("%w: to publish on the local network, keep port %d on the local network too", ErrInvalidPortChoice, plan.main)
	}

	answered := func(port int, proto string) bool {
		_, ok := chosen[refOf(port, proto)]
		return ok
	}
	var rest []Port
	for _, p := range svc.Ports {
		if !answered(p.ContainerPort, p.Protocol) && (p.ContainerPort != plan.main || p.Protocol == spec.PortProtocolUDP) {
			rest = append(rest, p)
		}
	}
	var listed []int
	for _, p := range svc.PublishedTCP {
		if !answered(p, "") && p != plan.main {
			listed = append(listed, p)
		}
	}
	_, published, err := splitPorts(rest, listed)
	if err != nil {
		return plan, "", err
	}
	plan.published = published

	for _, ref := range refs {
		c := chosen[ref]
		if c.Mode != PortModeKeep {
			continue
		}
		if ref == refOf(plan.main, "") {
			plan.hostPort, plan.bind = c.HostPort, c.Bind
			if c.Bind == PortBindLAN {
				plan.bind = opts.LANAddress
			}
			continue
		}
		bind := c.Bind
		if bind == PortBindLAN {
			// An empty bind follows the service's, the only way to carry an address.
			bind = ""
			plan.bind = opts.LANAddress
		}
		plan.published = append(plan.published, spec.PublishedPort{ContainerPort: ref.port, HostPort: c.HostPort, Protocol: ref.proto, Bind: bind})
	}
	if plan.bind != "" {
		// Ports nobody answered must not follow the service onto a wider address.
		for i, p := range plan.published {
			if p.Bind == "" && !answered(p.ContainerPort, p.Protocol) {
				plan.published[i].Bind = spec.PortBindPrivate
			}
		}
	}
	if err := spec.ValidatePublishedPorts(plan.published); err != nil {
		return plan, "", err
	}
	return plan, domain, nil
}

// checkCollisions refuses a chosen host port or domain that another service already takes.
func checkCollisions(f *File, plans map[string]portPlan, domains map[string]string, byService map[string]map[portRef]PortChoice) error {
	used := map[portRef]string{}
	claim := func(port int, proto, key string) error {
		if port == 0 {
			return nil
		}
		ref := refOf(port, proto)
		other, taken := used[ref]
		// Clashes the file already had between unanswered services behave as before.
		if taken && (byService[other] != nil || byService[key] != nil) {
			return fmt.Errorf("%w: host port %d/%s is used by both %q and %q", ErrInvalidPortChoice, port, ref.proto, other, key)
		}
		used[ref] = key
		return nil
	}
	for _, key := range sortedServiceNames(f) {
		plan, ok := plans[key]
		if !ok {
			var err error
			if plan, err = servicePorts(f.Services[key]); err != nil {
				return fmt.Errorf("service %q: %w", key, err)
			}
		}
		if err := claim(plan.hostPort, "", key); err != nil {
			return err
		}
		for _, p := range plan.published {
			if err := claim(p.HostPort, p.Protocol, key); err != nil {
				return err
			}
		}
	}
	for key, chosen := range byService {
		for _, c := range chosen {
			if c.Domain == "" {
				continue
			}
			for other, domain := range domains {
				if other != key && domain == c.Domain {
					return fmt.Errorf("%w: domain %q is used by both %q and %q", ErrInvalidPortChoice, c.Domain, key, other)
				}
			}
		}
	}
	return nil
}

// PortSuggestions proposes an answer per declared port, with what proxy labels say.
func (f *File) PortSuggestions() []ServicePortSuggestion {
	var out []ServicePortSuggestion
	for _, key := range sortedServiceNames(f) {
		svc := f.Services[key]
		labels := spec.ParseProxyLabels(svc.Labels)
		declared := declaredPorts(svc)
		routed := defaultRouted(svc)
		if labels.Port != 0 {
			routed = labels.Port
		}
		domain := ""
		if len(labels.PlainHosts) > 0 {
			if d, err := spec.ValidateAppDomain(labels.PlainHosts[0]); err == nil {
				domain = d
			}
		}
		s := ServicePortSuggestion{Service: key, UncarriedRules: labels.UncarriedRules, AccessControls: labels.AccessControls}
		for ref, hostPort := range declared {
			c := PortChoice{Service: key, ContainerPort: ref.port, Protocol: ref.proto, Mode: PortModeKeep, HostPort: hostPort, Bind: spec.PortBindPrivate}
			if ref == refOf(routed, "") && !slices.Contains(nonHTTPPorts, ref.port) {
				c.Mode, c.HostPort, c.Bind, c.Domain = PortModeDomain, 0, "", domain
			}
			s.Ports = append(s.Ports, c)
		}
		slices.SortFunc(s.Ports, func(a, b PortChoice) int {
			if a.ContainerPort != b.ContainerPort {
				return a.ContainerPort - b.ContainerPort
			}
			return len(a.Protocol) - len(b.Protocol)
		})
		if len(s.Ports) > 0 || len(s.UncarriedRules) > 0 || len(s.AccessControls) > 0 {
			out = append(out, s)
		}
	}
	return out
}
