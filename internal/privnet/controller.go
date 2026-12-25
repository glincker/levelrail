package privnet

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Source is the store surface the controller and the API both read.
type Source interface {
	ListApps(ctx context.Context) ([]store.App, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
	ListPrivateNetworks(ctx context.Context) ([]store.PrivateNetwork, error)
	ListPrivateNetworkRules(ctx context.Context) ([]store.PrivateNetworkRule, error)
}

// Runtime is the Docker surface the controller needs.
type Runtime interface {
	EnsureNetwork(ctx context.Context, name string) (string, error)
	RemoveNetwork(ctx context.Context, name string) error
	ListNetworksByPrefix(ctx context.Context, prefix string) ([]docker.NetworkInfo, error)
	ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error)
	NetworkConnect(ctx context.Context, network, containerID string) error
	NetworkDisconnect(ctx context.Context, network, containerID string, force bool) error
}

// Controller keeps Docker networks in line with private networks and rules.
type Controller struct {
	src        Source
	rt         Runtime
	prefix     string
	instanceID string
	nodeID     string
	held       func() string
}

// NewController builds the enforcer. prefix must match the application
// controller's network prefix so per-app networks resolve to app IDs.
func NewController(src Source, rt Runtime, prefix, instanceID string) *Controller {
	return &Controller{src: src, rt: rt, prefix: application.NetworkPrefixOrDefault(prefix), instanceID: instanceID}
}

// WithHold sets why no network, and no connection of an unknown container, may be removed for now; f returns "" when removal is allowed.
func (c *Controller) WithHold(f func() string) *Controller {
	c.held = f
	return c
}

// ForNode names the controller for one remote node's runtime.
func (c *Controller) ForNode(nodeID string) *Controller {
	cp := *c
	cp.nodeID = nodeID
	return &cp
}

// Name implements reconcile.Controller.
func (c *Controller) Name() string {
	if c.nodeID != "" {
		return "privnet/" + c.nodeID
	}
	return "privnet"
}

// Reconcile implements reconcile.Controller.
func (c *Controller) Reconcile(ctx context.Context) (reconcile.Result, error) {
	nets, rules, apps, err := Load(ctx, c.src)
	if err != nil {
		return result(false, "LoadFailed", err), err
	}
	containers, err := c.rt.ListByPrefix(ctx, "")
	if err != nil {
		return result(false, "ListContainersFailed", err), fmt.Errorf("privnet: list containers: %w", err)
	}
	services, err := c.src.ListDesiredServices(ctx)
	if err != nil {
		return result(false, "LoadFailed", err), fmt.Errorf("privnet: list services: %w", err)
	}
	owner := AppOwners(c.prefix, apps, containers)
	links := Links(c.prefix, nets, rules)
	want := make(map[string]map[string]bool, len(links))
	for _, l := range links {
		set := make(map[string]bool, len(l.Apps))
		for _, a := range l.Apps {
			set[a] = true
		}
		want[l.Name] = set
	}

	var firstErr error
	note := func(err error) {
		if err != nil {
			slog.Warn("privnet reconcile step failed", slog.String("controller", c.Name()), slog.String("error", err.Error()))
			if firstErr == nil {
				firstErr = err
			}
		}
	}

	for _, l := range links {
		if _, err := c.rt.EnsureNetwork(ctx, l.Name); err != nil {
			note(fmt.Errorf("ensure network %q: %w", l.Name, err))
			continue
		}
		names := Names(l.Apps, apps, services)
		for _, ct := range containers {
			if !ct.Running || !want[l.Name][owner[ct.ID]] {
				continue
			}
			note(c.attach(ctx, l.Name, ct, names, owner[ct.ID]))
		}
	}

	observed, err := c.rt.ListNetworksByPrefix(ctx, c.prefix+"-p")
	if err != nil {
		note(fmt.Errorf("list private networks: %w", err))
	}
	held := c.held != nil && c.held() != ""
	for _, n := range observed {
		if !c.managed(n) {
			continue
		}
		members, keep := want[n.Name]
		for _, ct := range containers {
			// While held, only a container whose app is known can have lost its membership on purpose.
			if held && owner[ct.ID] == "" {
				continue
			}
			if attached(ct, n.Name) && (!keep || !members[owner[ct.ID]]) {
				note(c.rt.NetworkDisconnect(ctx, n.Name, ct.ID, true))
			}
		}
		if !keep && !held {
			note(c.rt.RemoveNetwork(ctx, n.Name))
		}
	}

	if firstErr != nil {
		return result(false, "EnforceFailed", firstErr), firstErr
	}
	return result(true, "Enforced", nil), nil
}

// attach joins ct to network with its DNS aliases, reconnecting once when an
// existing endpoint carries the wrong ones. Runtimes without alias support only join.
func (c *Controller) attach(ctx context.Context, network string, ct docker.ContainerState, names NameSet, app string) error {
	aliaser, ok := c.rt.(docker.NetworkAliasRuntime)
	var aliases []string
	var owned bool
	if ok {
		aliases, owned = names.forContainer(app, ct.Name)
	}
	if owned && len(aliases) > 0 {
		withheld, err := application.NameWithheld(ctx, c.rt, app, ct)
		if err != nil {
			return fmt.Errorf("check held release %q: %w", ct.Name, err)
		}
		if withheld {
			aliases = nil
		}
	}
	if attached(ct, network) {
		// A service container left with no names still has to lose stale ones.
		if !owned {
			return nil
		}
		current, err := aliaser.NetworkAliases(ctx, network, ct.ID)
		if err != nil {
			return fmt.Errorf("read aliases on %q: %w", network, err)
		}
		if names.matches(current, aliases) {
			return nil
		}
		if err := c.rt.NetworkDisconnect(ctx, network, ct.ID, true); err != nil {
			return fmt.Errorf("reconnect to %q for aliases: %w", network, err)
		}
	}
	if len(aliases) == 0 {
		return c.rt.NetworkConnect(ctx, network, ct.ID)
	}
	return aliaser.NetworkConnectAliased(ctx, network, ct.ID, aliases)
}

// reservedDatabasePrefix is the DNS form of managed databases (db-<name>).
const reservedDatabasePrefix = "db-"

// reservedName reports names no app may answer to, whoever claims them.
func reservedName(name string) bool {
	return name == "localhost" || strings.HasPrefix(name, reservedDatabasePrefix)
}

// NameSet holds the DNS names the members of one Docker network answer to.
type NameSet struct {
	services map[string]map[string][]string // app ID, service name, aliases
	withheld map[string]map[string]bool     // app ID, candidate names not published
	claimed  map[string]map[string]bool     // every taken name and who claims it
	appNames map[string]string              // member app ID to name
}

// Names works out each member service's aliases: the app name and the stack
// service name, each only when it is not reserved and no other app claims it.
func Names(members []string, apps []store.App, services []store.DesiredService) NameSet {
	set := NameSet{services: map[string]map[string][]string{}, withheld: map[string]map[string]bool{}, claimed: map[string]map[string]bool{}}
	claim := func(name, app string) {
		name = strings.ToLower(name)
		if set.claimed[name] == nil {
			set.claimed[name] = map[string]bool{}
		}
		set.claimed[name][app] = true
	}
	// App names, service names and extra mesh names are registered install wide.
	appName := map[string]string{}
	set.appNames = appName
	for _, a := range apps {
		claim(a.Name, a.ID)
		if slices.Contains(members, a.ID) {
			appName[a.ID] = a.Name
		}
	}
	short := map[string]string{} // service name to stack service name
	var mine []store.DesiredService
	for _, s := range services {
		owner := s.AppID
		if owner == "" {
			owner = s.Name
		}
		claim(s.Name, owner)
		for _, n := range s.InternalDNSNames {
			claim(n, owner)
		}
		if _, ok := appName[s.AppID]; !ok {
			continue
		}
		mine = append(mine, s)
		// A member also resolves its siblings by this name on its own network.
		if key, ok := strings.CutPrefix(s.Name, s.AppID+"-"); ok && key != "" {
			short[s.Name] = key
			claim(key, s.AppID)
		}
	}
	for _, s := range mine {
		var aliases []string
		for _, name := range append([]string{appName[s.AppID], short[s.Name]}, s.InternalDNSNames...) {
			switch {
			case name == "" || slices.Contains(aliases, name):
			case reservedName(strings.ToLower(name)) || len(set.claimed[strings.ToLower(name)]) > 1:
				if set.withheld[s.AppID] == nil {
					set.withheld[s.AppID] = map[string]bool{}
				}
				set.withheld[s.AppID][name] = true
			default:
				aliases = append(aliases, name)
			}
		}
		if set.services[s.AppID] == nil {
			set.services[s.AppID] = map[string][]string{}
		}
		set.services[s.AppID][s.Name] = aliases
	}
	return set
}

// App returns every name app answers to on the network, app name first.
func (n NameSet) App(app string) []string {
	seen := map[string]bool{}
	for _, aliases := range n.services[app] {
		for _, a := range aliases {
			seen[a] = true
		}
	}
	var first []string
	if name := n.appNames[app]; seen[name] {
		first = []string{name}
		delete(seen, name)
	}
	return append(first, sortedKeys(seen)...)
}

// Withheld returns the names app would answer to but does not, because they
// are reserved or another app claims them.
func (n NameSet) Withheld(app string) []string {
	return sortedKeys(n.withheld[app])
}

func sortedKeys(set map[string]bool) []string {
	var out []string
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// forContainer reports false for containers no service owns (jobs, sidecars),
// so they never answer to a member's name.
func (n NameSet) forContainer(app, container string) ([]string, bool) {
	for service, aliases := range n.services[app] {
		if application.OwnsContainer(service, container) {
			return aliases, true
		}
	}
	return nil, false
}

// matches compares only candidate names, ignoring aliases Docker adds itself.
func (n NameSet) matches(current, want []string) bool {
	for _, w := range want {
		if !slices.Contains(current, w) {
			return false
		}
	}
	for _, c := range current {
		if n.claimed[strings.ToLower(c)] != nil && !slices.Contains(want, c) {
			return false
		}
	}
	return true
}

func (c *Controller) managed(n docker.NetworkInfo) bool {
	if !strings.HasPrefix(n.Name, c.prefix+"-pn-") && !strings.HasPrefix(n.Name, c.prefix+"-pl-") {
		return false
	}
	owner, ok := n.Labels[spec.InstanceLabelKey]
	return c.instanceID == "" || !ok || owner == c.instanceID
}

func attached(ct docker.ContainerState, network string) bool {
	for _, n := range ct.Networks {
		if n.Name == network {
			return true
		}
	}
	return false
}

func result(ok bool, reason string, err error) reconcile.Result {
	status := reconcile.ConditionTrue
	if !ok {
		status = reconcile.ConditionFalse
	}
	cond := reconcile.Condition{Type: reconcile.ConditionTypeReady, Status: status, Reason: reason}
	if err != nil {
		cond.Message = err.Error()
	}
	return reconcile.Result{Conditions: []reconcile.Condition{cond}}
}

// Load reads networks, rules and apps from the store in evaluator form.
func Load(ctx context.Context, src Source) ([]Network, []Rule, []store.App, error) {
	pn, err := src.ListPrivateNetworks(ctx)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("privnet: %w", err)
	}
	pr, err := src.ListPrivateNetworkRules(ctx)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("privnet: %w", err)
	}
	apps, err := src.ListApps(ctx)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("privnet: %w", err)
	}
	nets := make([]Network, 0, len(pn))
	for _, n := range pn {
		nets = append(nets, Network{ID: n.ID, Name: n.Name, DefaultDeny: n.DefaultDeny, Members: n.Members})
	}
	rules := make([]Rule, 0, len(pr))
	for _, r := range pr {
		rules = append(rules, Rule{ID: r.ID, From: r.FromApp, To: r.ToApp})
	}
	return nets, rules, apps, nil
}

// AppOwners maps container ID to app ID using the per-app network each
// container is attached to.
func AppOwners(prefix string, apps []store.App, containers []docker.ContainerState) map[string]string {
	byNet := make(map[string]string, len(apps))
	for _, a := range apps {
		byNet[application.NetworkName(prefix, a.ID)] = a.ID
	}
	out := map[string]string{}
	for _, ct := range containers {
		for _, n := range ct.Networks {
			if id, ok := byNet[n.Name]; ok {
				out[ct.ID] = id
				break
			}
		}
	}
	return out
}

// SharedNetworks returns, per unordered app pair, whether some container of
// each app is attached to one common Docker network besides per-app ones.
func SharedNetworks(prefix string, apps []store.App, containers []docker.ContainerState) map[[2]string]bool {
	owner := AppOwners(prefix, apps, containers)
	nets := map[string]map[string]bool{}
	for _, ct := range containers {
		app, ok := owner[ct.ID]
		if !ok {
			continue
		}
		for _, n := range ct.Networks {
			if !strings.HasPrefix(n.Name, prefix+"-p") {
				continue
			}
			if nets[n.Name] == nil {
				nets[n.Name] = map[string]bool{}
			}
			nets[n.Name][app] = true
		}
	}
	out := map[[2]string]bool{}
	for _, members := range nets {
		for a := range members {
			for b := range members {
				if a < b {
					out[[2]string{a, b}] = true
				}
			}
		}
	}
	return out
}

// PairKey is the map key SharedNetworks uses for an unordered pair.
func PairKey(a, b string) [2]string { return pairKey(a, b) }
