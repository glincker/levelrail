package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/firewall"
)

// publishedPortRuleLabelPrefix tags the allow rules owned by per-port public binds.
const publishedPortRuleLabelPrefix = "published-port:"

func publishedPortRuleLabel(service string, p store.PublishedPort) string {
	return publishedPortRuleLabelPrefix + service + ":" + strconv.Itoa(p.HostPort) + "/" + p.EffectiveProtocol()
}

// syncPublishedPortRules keeps exactly one allow rule per published port of
// svc whose own bind is public, and removes tagged rules for any other port.
func (rt *Router) syncPublishedPortRules(ctx context.Context, svc store.DesiredService) error {
	want := map[string]store.PublishedPort{}
	for _, p := range svc.PublishedPorts {
		if p.Bind == spec.PortBindPublic && p.ContainerPort != svc.Port {
			want[publishedPortRuleLabel(svc.Name, p)] = p
		}
	}
	rules, err := rt.firewallRules.ListFirewallRules(ctx)
	if err != nil {
		return fmt.Errorf("list firewall rules: %w", err)
	}
	prefix := publishedPortRuleLabelPrefix + svc.Name + ":"
	for _, r := range rules {
		if !strings.HasPrefix(r.Label, prefix) {
			continue
		}
		if _, keep := want[r.Label]; keep {
			delete(want, r.Label)
			continue
		}
		if err := rt.firewallRules.DeleteFirewallRule(ctx, r.ID); err != nil && !errors.Is(err, store.ErrFirewallRuleNotFound) {
			return fmt.Errorf("remove firewall rule %s: %w", r.Label, err)
		}
	}
	for label, p := range want {
		id, err := randomFirewallRuleID()
		if err != nil {
			return fmt.Errorf("firewall rule id: %w", err)
		}
		rule := store.FirewallRule{ID: id, Port: p.HostPort, Protocol: p.EffectiveProtocol(), Action: store.FirewallRuleActionAllow,
			Label: label, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
		if err := rt.firewallRules.SaveFirewallRule(ctx, rule); err != nil {
			return fmt.Errorf("save firewall rule %s: %w", label, err)
		}
	}
	return nil
}

// appFirewallRules splits rules into the ones Levelrail added for app and the rest.
func appFirewallRules(rules []store.FirewallRule, app string) (own, others []store.FirewallRule) {
	for _, r := range rules {
		if r.Label == exposureRuleLabelPrefix+app || strings.HasPrefix(r.Label, publishedPortRuleLabelPrefix+app+":") {
			own = append(own, r)
		} else {
			others = append(others, r)
		}
	}
	return own, others
}

// undoFirewallRules lists app's own rules for the undo entry, so a restore reopens exactly those.
func (rt *Router) undoFirewallRules(ctx context.Context, app string) []store.FirewallRule {
	rules, err := rt.firewallRules.ListFirewallRules(ctx)
	if err != nil {
		rt.logger.Warn("api: delete app: list firewall rules failed", slog.String("error", err.Error()), slog.String("name", app))
		return nil
	}
	own, _ := appFirewallRules(rules, app)
	return own
}

// portStillNeeded reports whether an app or database not in skip publishes this port to the network.
func (rt *Router) portStillNeeded(ctx context.Context, skip map[string]bool, port int, protocol string) (bool, error) {
	public := func(bind string) bool {
		ip, err := bindaddr.Resolve(bind)
		return err != nil || (ip != "127.0.0.1" && ip != "::1")
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return false, fmt.Errorf("list apps: %w", err)
	}
	for _, s := range svcs {
		if skip[s.Name] || s.NodeID != "" {
			continue
		}
		if protocol == store.PortProtocolTCP && s.HostPort != nil && *s.HostPort == port && isDirectExposure(&s) {
			return true, nil
		}
		for _, p := range s.PublishedPorts {
			if p.HostPort == port && p.EffectiveProtocol() == protocol &&
				(p.Bind == spec.PortBindPublic || (p.Bind == "" && s.BindAddress != "" && public(s.BindAddress))) {
				return true, nil
			}
		}
		streams, err := rt.apps.ListAppStreamsForService(ctx, s.Name)
		if err != nil {
			return false, fmt.Errorf("list streams: %w", err)
		}
		for _, st := range streams {
			if st.HostPort == port && st.Protocol == protocol {
				return true, nil
			}
		}
	}
	if rt.databases == nil || protocol != store.PortProtocolTCP {
		return false, nil
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return false, fmt.Errorf("list databases: %w", err)
	}
	for _, d := range dbs {
		if d.NodeID == "" && d.PubliclyAccessible && d.PublicPort == port && d.PublicBindAddress != "" && public(d.PublicBindAddress) {
			return true, nil
		}
	}
	return false, nil
}

// removeAppFirewallRules closes the ports opened for a deleted app. A rule that is the only one letting
// another app or database be reached stays. retained names copies of the app that are about to go.
func (rt *Router) removeAppFirewallRules(ctx context.Context, app string, retained []store.DeployURL) {
	warn := func(msg string, err error) {
		rt.logger.Warn("api: delete app: "+msg, slog.String("error", err.Error()), slog.String("name", app))
	}
	rules, err := rt.firewallRules.ListFirewallRules(ctx)
	if err != nil {
		warn("list firewall rules failed", err)
		return
	}
	own, others := appFirewallRules(rules, app)
	skip := map[string]bool{app: true}
	for _, c := range retained {
		skip[c.ServiceName] = true
	}
	for _, r := range own {
		covered := false
		for _, o := range others {
			covered = covered || (o.Port == r.Port && o.Protocol == r.Protocol && o.NodeID == r.NodeID &&
				o.Action == store.FirewallRuleActionAllow && o.SourceCIDR == "")
		}
		if !covered {
			needed, err := rt.portStillNeeded(ctx, skip, r.Port, r.Protocol)
			if err != nil {
				warn("check port use failed, rule kept", err)
				continue
			}
			if needed {
				continue
			}
		}
		if err := rt.firewallRules.DeleteFirewallRule(ctx, r.ID); err != nil && !errors.Is(err, store.ErrFirewallRuleNotFound) {
			warn("remove firewall rule failed", err)
		}
	}
}

// restoreAppFirewallRules reopens the rules saved at delete, except for ports someone else holds by now.
// Only allow rules of this node come back, and each passes the check a new rule does.
func (rt *Router) restoreAppFirewallRules(ctx context.Context, app string, saved []store.FirewallRule) {
	if len(saved) == 0 {
		return
	}
	warn := func(msg string, err error) {
		rt.logger.Warn("api: restore app: "+msg, slog.String("error", err.Error()), slog.String("name", app))
	}
	rules, err := rt.firewallRules.ListFirewallRules(ctx)
	if err != nil {
		warn("list firewall rules failed", err)
		return
	}
	have := map[string]bool{}
	own, _ := appFirewallRules(rules, app)
	for _, r := range own {
		have[r.Label+"/"+strconv.Itoa(r.Port)+"/"+r.Protocol] = true
	}
	own, _ = appFirewallRules(saved, app)
	for _, r := range own {
		if r.Action != store.FirewallRuleActionAllow || r.NodeID != "" || have[r.Label+"/"+strconv.Itoa(r.Port)+"/"+r.Protocol] {
			continue
		}
		check := firewall.Rule{Port: r.Port, Proto: r.Protocol, SourceCIDR: r.SourceCIDR, Action: firewall.ActionAllow}
		if err := firewall.Validate(check, rt.firewallRequiredPorts); err != nil {
			warn("saved firewall rule refused", err)
			continue
		}
		needed, err := rt.portStillNeeded(ctx, map[string]bool{app: true}, r.Port, r.Protocol)
		if err != nil || needed {
			if err != nil {
				warn("check port use failed, rule not restored", err)
			}
			continue
		}
		if r.ID, err = randomFirewallRuleID(); err != nil {
			warn("firewall rule id failed", err)
			return
		}
		r.CreatedAt = time.Now().UTC().Format(time.RFC3339)
		if err := rt.firewallRules.SaveFirewallRule(ctx, r); err != nil {
			warn("save firewall rule failed", err)
		}
	}
}
