package compose

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/spec"
)

const defaultNetworkKey = "default"

// networkDef is one top level networks: entry.
type networkDef struct {
	external        bool
	subnet, gateway string
}

// networkAttachment is what a service asks for on one network.
type networkAttachment struct {
	aliases []string
	address string
}

// networkConfig is every networks: block of a file. Problems block an import;
// notes name settings that are read but not applied.
type networkConfig struct {
	defs     map[string]networkDef
	services map[string]map[string]networkAttachment
	problems []string
	notes    []string
}

// parseNetworkConfigs reads the bodies the name-only Networks types drop.
func parseNetworkConfigs(data []byte) (networkConfig, error) {
	// ref: 4535adabd210
	var raw struct {
		Networks map[string]any `yaml:"networks"`
		Services map[string]struct {
			Networks any `yaml:"networks"`
		} `yaml:"services"`
	}
	c := networkConfig{defs: map[string]networkDef{}, services: map[string]map[string]networkAttachment{}}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return c, fmt.Errorf("compose: parse networks: %w", err)
	}
	for _, name := range sortedKeys(raw.Networks) {
		c.defs[name] = c.parseDef("networks."+name, raw.Networks[name])
	}
	for _, svc := range sortedKeys(raw.Services) {
		c.services[svc] = c.parseMembership(fmt.Sprintf("service %q: networks", svc), raw.Services[svc].Networks)
	}
	return c, nil
}

// DropFixedNetworks removes subnets, gateways and fixed addresses but keeps aliases, for a copy
// that runs next to the original and cannot share its ranges.
func (f *File) DropFixedNetworks() {
	for name, d := range f.networks.defs {
		d.subnet, d.gateway = "", ""
		f.networks.defs[name] = d
	}
	for _, joined := range f.networks.services {
		for network, ask := range joined {
			ask.address = ""
			joined[network] = ask
		}
	}
}

// StripFixedNetworks is DropFixedNetworks on the text of a file that already parsed, for a copy
// that is stored and deployed again from it. body is returned as it is when nothing is fixed.
func StripFixedNetworks(body []byte) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("compose: parse: %w", err)
	}
	if len(doc.Content) == 0 {
		return body, nil
	}
	root, removed := doc.Content[0], false
	for _, networks := range mappingValues(root, "networks") {
		for _, def := range mappingValues(networks, "") {
			removed = dropMappingKey(def, "ipam") || removed
		}
	}
	for _, services := range mappingValues(root, "services") {
		for _, svc := range mappingValues(services, "") {
			for _, networks := range mappingValues(svc, "networks") {
				for _, ask := range mappingValues(networks, "") {
					removed = dropMappingKey(ask, "ipv4_address") || removed
				}
			}
		}
	}
	if !removed {
		return body, nil
	}
	return encodeDocument(&doc)
}

// mappingLayers is a mapping and every mapping merged into it with <<, aliases followed.
func mappingLayers(n *yaml.Node) []*yaml.Node {
	n = resolveAlias(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	out := []*yaml.Node{n}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != "<<" {
			continue
		}
		merged := []*yaml.Node{n.Content[i+1]}
		if list := resolveAlias(n.Content[i+1]); list != nil && list.Kind == yaml.SequenceNode {
			merged = list.Content
		}
		for _, m := range merged {
			out = append(out, mappingLayers(m)...)
		}
	}
	return out
}

// mappingValues lists the values under key in every layer of n, or all values for "".
func mappingValues(n *yaml.Node, key string) []*yaml.Node {
	var out []*yaml.Node
	for _, m := range mappingLayers(n) {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if k := m.Content[i].Value; k == key || (key == "" && k != "<<") {
				out = append(out, m.Content[i+1])
			}
		}
	}
	return out
}

func dropMappingKey(n *yaml.Node, key string) bool {
	removed := false
	for _, m := range mappingLayers(n) {
		for i := 0; i+1 < len(m.Content); {
			if m.Content[i].Value != key {
				i += 2
				continue
			}
			m.Content = slices.Delete(m.Content, i, i+2)
			removed = true
		}
	}
	return removed
}

func (c *networkConfig) problem(format string, args ...any) {
	c.problems = append(c.problems, fmt.Sprintf(format, args...))
}

func (c *networkConfig) note(format string, args ...any) {
	c.notes = append(c.notes, fmt.Sprintf(format, args...))
}

func (c *networkConfig) parseDef(at string, body any) networkDef {
	var d networkDef
	if body == nil {
		return d
	}
	m, ok := body.(map[string]any)
	if !ok {
		c.problem("%s: must be a mapping", at)
		return d
	}
	if ext, set := m["external"]; set && ext != false && ext != nil {
		// Its driver and addresses belong to whoever made it, so nothing else here applies.
		c.note("%s.external: the existing network is not joined, services use this app's own network", at)
		return networkDef{external: true}
	}
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch {
		case unset(v) || strings.HasPrefix(k, "x-") || k == "external" || k == "labels" || k == "attachable":
		case k == "driver":
			if v != "bridge" {
				c.problem("%s.driver: only bridge is supported", at)
			}
		case k == "driver_opts":
			c.problem("%s.driver_opts: driver options are not allowed", at)
		case k == "ipam":
			d.subnet, d.gateway = c.parseIPAM(at+".ipam", v)
		case k == "name":
			c.note("%s.name: not used, the network gets a name of its own for this app", at)
		case k == "internal":
			c.note("%s.internal: not enforced, services keep outbound access through the app network", at)
		default:
			c.note("%s.%s: not applied", at, k)
		}
	}
	return d
}

func (c *networkConfig) parseIPAM(at string, body any) (subnet, gateway string) {
	m, ok := body.(map[string]any)
	if !ok {
		c.problem("%s: must be a mapping", at)
		return "", ""
	}
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch {
		case unset(v) || strings.HasPrefix(k, "x-"):
		case k == "driver":
			if v != "default" {
				c.problem("%s.driver: only the default address driver is supported", at)
			}
		case k == "config":
			subnet, gateway = c.parsePool(at+".config", v)
		default:
			c.problem("%s.%s: not supported", at, k)
		}
	}
	return subnet, gateway
}

func (c *networkConfig) parsePool(at string, body any) (subnet, gateway string) {
	list, ok := body.([]any)
	if !ok || len(list) != 1 {
		c.problem("%s: must be a list with one IPv4 subnet", at)
		return "", ""
	}
	pool, ok := list[0].(map[string]any)
	if !ok {
		c.problem("%s: must be a list with one IPv4 subnet", at)
		return "", ""
	}
	for _, k := range sortedKeys(pool) {
		s, isText := pool[k].(string)
		switch {
		case unset(pool[k]):
		case k == "subnet" && isText:
			subnet = s
		case k == "gateway" && isText:
			gateway = s
		default:
			c.problem("%s.%s: not supported, use subnet and gateway", at, k)
		}
	}
	return subnet, gateway
}

func (c *networkConfig) parseMembership(at string, body any) map[string]networkAttachment {
	out := map[string]networkAttachment{}
	m, ok := body.(map[string]any)
	if !ok {
		// The Networks type already refused anything but a list or a map.
		list, _ := body.([]any)
		for _, item := range list {
			out[fmt.Sprint(item)] = networkAttachment{}
		}
		return out
	}
	for _, name := range sortedKeys(m) {
		out[name] = c.parseAttachment(at+"."+name, m[name])
	}
	return out
}

func (c *networkConfig) parseAttachment(at string, body any) networkAttachment {
	var a networkAttachment
	if body == nil {
		return a
	}
	m, ok := body.(map[string]any)
	if !ok {
		c.problem("%s: must be a mapping", at)
		return a
	}
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch {
		case unset(v) || strings.HasPrefix(k, "x-"):
		case k == "aliases":
			list, ok := v.([]any)
			if !ok {
				c.problem("%s.aliases: must be a list of names", at)
				continue
			}
			for _, item := range list {
				a.aliases = append(a.aliases, fmt.Sprint(item))
			}
		case k == "ipv4_address":
			a.address = fmt.Sprint(v)
		case k == "driver_opts":
			c.problem("%s.driver_opts: driver options are not allowed", at)
		default:
			c.note("%s.%s: not applied", at, k)
		}
	}
	return a
}

func unset(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case bool:
		return !t
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

// networkMembers lists the services on a network. As in Compose, a service
// that names no network is on the default one.
func (f *File) networkMembers(network string) []string {
	var out []string
	for _, name := range sortedServiceNames(f) {
		joined := f.networks.services[name]
		_, listed := joined[network]
		implicit := network == defaultNetworkKey && len(joined) == 0 && f.Services[name].HostAccess.NetworkMode == ""
		if listed || implicit {
			out = append(out, name)
		}
	}
	return out
}

// appliedNetworks resolves which networks are really created and who joins them.
// A network with no subnet, alias or address adds nothing over the app network
// and is left out, so files that only name networks deploy as before.
func (f *File) appliedNetworks() (map[string][]spec.ServiceNetwork, []error) {
	var errs []error
	for _, p := range f.networks.problems {
		errs = append(errs, fmt.Errorf("%s", p))
	}
	out := map[string][]spec.ServiceNetwork{}
	subnets := map[string]netip.Prefix{}
	for _, network := range f.networkKeys() {
		def, declared := f.networks.defs[network]
		if f.TolerateUndeclaredNetworks && !declared && network != defaultNetworkKey {
			continue
		}
		if def.subnet != "" || def.gateway != "" {
			if err := (spec.ServiceNetwork{Name: network, Subnet: def.subnet, Gateway: def.gateway}).Validate(); err != nil {
				errs = append(errs, fmt.Errorf("networks.%s.ipam.config.%w", network, err))
				continue
			}
			p, _ := spec.ParseNetworkSubnet(def.subnet)
			for _, other := range sortedKeys(subnets) {
				if subnets[other].Overlaps(p) {
					errs = append(errs, fmt.Errorf("networks.%s.ipam.config.subnet: overlaps networks.%s", network, other))
				}
			}
			subnets[network] = p
		}
		members, memberErrs := f.networkMemberships(network, def, declared || network == defaultNetworkKey)
		errs = append(errs, memberErrs...)
		for svc, m := range members {
			out[svc] = append(out[svc], m)
		}
	}
	return out, errs
}

func (f *File) networkMemberships(network string, def networkDef, declared bool) (map[string]spec.ServiceNetwork, []error) {
	var errs []error
	out := map[string]spec.ServiceNetwork{}
	holders := map[string]string{}
	needed := def.subnet != ""
	for _, svc := range f.networkMembers(network) {
		at := fmt.Sprintf("service %q: networks.%s", svc, network)
		ask := f.networks.services[svc][network]
		m := spec.ServiceNetwork{Name: network, Subnet: def.subnet, Gateway: def.gateway, IPv4Address: ask.address}
		for _, a := range ask.aliases {
			if _, taken := f.Services[a]; taken && a != svc {
				errs = append(errs, fmt.Errorf("%s.aliases: %q is the name of another service", at, a))
			}
			// The service name already resolves on the app network.
			if a != svc && !slices.Contains(m.Aliases, a) {
				m.Aliases = append(m.Aliases, a)
			}
		}
		asks := len(m.Aliases) > 0 || m.IPv4Address != ""
		switch {
		case !declared:
			errs = append(errs, fmt.Errorf("%s: the network is not declared under the top level networks, %s", at, declareNetworkHint(network)))
		case asks && def.external:
			errs = append(errs, fmt.Errorf("%s: aliases and ipv4_address are not supported on an external network", at))
		case asks:
			if err := m.Validate(); err != nil {
				errs = append(errs, fmt.Errorf("%s.%w", at, err))
			}
		}
		if m.IPv4Address != "" {
			// A count that does not parse is reported by the translation.
			if n, err := replicasForService(f.Services[svc], f.InterpVars); err == nil && n > 1 {
				errs = append(errs, fmt.Errorf("service %q: ipv4_address cannot be combined with more than one replica", svc))
			}
			if other := holders[m.IPv4Address]; other != "" {
				errs = append(errs, fmt.Errorf("%s.ipv4_address: already used by service %q", at, other))
			}
			holders[m.IPv4Address] = svc
		}
		needed = needed || asks
		out[svc] = m
	}
	if !needed {
		return nil, errs
	}
	for _, svc := range sortedKeys(out) {
		if f.Services[svc].HostAccess.NetworkMode != "" {
			errs = append(errs, fmt.Errorf("service %q: networks.%s: cannot be combined with network_mode", svc, network))
		}
	}
	return out, errs
}

// networkKeys is every network named at the top level or by a service.
func (f *File) networkKeys() []string {
	seen := map[string]bool{}
	for k := range f.networks.defs {
		seen[k] = true
	}
	for _, joined := range f.networks.services {
		for k := range joined {
			seen[k] = true
		}
	}
	return sortedKeys(seen)
}

func validateNetworks(f *File) []error {
	_, errs := f.appliedNetworks()
	return errs
}

func (f *File) joinsNetwork() bool {
	for _, joined := range f.networks.services {
		if len(joined) > 0 {
			return true
		}
	}
	return false
}

// networkNotices says what a networks: block did: what was created, and what
// was read but has no effect.
func (f *File) networkNotices() []Notice {
	if !f.declaresCustomNetworks() {
		return nil
	}
	applied, errs := f.appliedNetworks()
	if len(errs) > 0 {
		return f.withNetworkNotes([]Notice{{Level: NoticeLevelWarning,
			Message: "networks: cannot be applied until the errors in this file are fixed"}})
	}
	// Joining without asking for a subnet, alias or address changes nothing.
	if len(applied) == 0 && f.joinsNetwork() {
		return f.withNetworkNotes([]Notice{{Level: NoticeLevelWarning,
			Message: "networks: is declared but not enforced; every service in this app shares one network and can already reach every other service, regardless of any networks: assignment"}})
	}
	if len(applied) == 0 {
		return f.withNetworkNotes([]Notice{{Level: NoticeLevelWarning,
			Message: "networks: is declared but no service joins one, so every service shares the app network and can reach the others"}})
	}
	names := map[string]bool{}
	for _, list := range applied {
		for _, n := range list {
			names[n.Name] = true
		}
	}
	return f.withNetworkNotes([]Notice{{Level: NoticeLevelWarning,
		Message: "networks: " + strings.Join(sortedKeys(names), ", ") + " applied for subnets, aliases and static addresses on the local server, not on other nodes; services are not isolated from each other because every service also stays on the app's shared network"}})
}

func declareNetworkHint(network string) string {
	return fmt.Sprintf("declare it with:\nnetworks:\n  %s: {}", network)
}

func (f *File) undeclaredNetworkNotices() []Notice {
	if !f.TolerateUndeclaredNetworks {
		return nil
	}
	var out []Notice
	for _, network := range f.networkKeys() {
		if _, declared := f.networks.defs[network]; declared || network == defaultNetworkKey || len(f.networkMembers(network)) == 0 {
			continue
		}
		out = append(out, Notice{Level: NoticeLevelWarning, Message: fmt.Sprintf("network %q is not declared under the top level networks and is ignored; a later release will refuse it, %s", network, declareNetworkHint(network))})
	}
	return out
}

func (f *File) withNetworkNotes(out []Notice) []Notice {
	for _, n := range f.networks.notes {
		out = append(out, Notice{Level: NoticeLevelNote, Message: n})
	}
	return out
}
