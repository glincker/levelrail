// Package appreach answers who can reach an app through its domains and plans the web firewall
// rules behind the one click access presets.
package appreach

import (
	"net/netip"
	"path"
	"strings"

	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// Reach is the widest audience of one address.
type Reach string

// Audiences, narrowest first.
const (
	ReachNobody    Reach = "nobody"
	ReachMachine   Reach = "machine"
	ReachLocal     Reach = "local"
	ReachAddresses Reach = "addresses"
	ReachInternet  Reach = "internet"
	ReachUnknown   Reach = "unknown"
)

var (
	cgnat       = netip.MustParsePrefix("100.64.0.0/10")
	dockerRange = netip.MustParsePrefix("172.16.0.0/12")
)

// ReachOf names the audience of a list of allowed sources.
func ReachOf(allowed []netip.Prefix) Reach {
	out := ReachNobody
	for _, p := range allowed {
		switch a := p.Addr().Unmap(); {
		case p.Bits() == 0:
			return ReachInternet
		case a.IsLoopback():
			if out == ReachNobody {
				out = ReachMachine
			}
		case localPrefix(p):
			if out != ReachAddresses {
				out = ReachLocal
			}
		default:
			out = ReachAddresses
		}
	}
	return out
}

func localPrefix(p netip.Prefix) bool {
	return coversPrefix(append(localPrefixes(), dockerRange, cgnat), p)
}

// RuleView is what the ordered firewall rules let through to one host.
type RuleView struct {
	// Closed is true when a rule turns everyone else away.
	Closed  bool
	Allowed []netip.Prefix
	// Own is the part of Allowed that rules for this very host let through.
	Own []netip.Prefix
	// OtherAllowed counts sources let through by rules that cover every host.
	OtherAllowed int
	// OpenPaths stay reachable for everyone although the host is closed.
	OpenPaths []string
	// Custom is true when a rule this view cannot summarise lets some requests through.
	Custom bool
}

// Reach is the audience of the host's pages, open paths aside.
func (v RuleView) Reach() Reach {
	if !v.Closed {
		return ReachInternet
	}
	return ReachOf(v.Allowed)
}

// View walks the enabled rules for host in evaluation order. It never reports a host more closed than it is.
func View(rules []edgefw.Rule, host string) RuleView {
	// A family is closed once a deny covers all of it.
	var v RuleView
	var closed4, closed6 bool
	for _, r := range rules {
		if !r.Enabled || (r.Scope != "" && r.Scope != host) {
			continue
		}
		ips, paths, other, applies := split(r, host)
		if !applies {
			continue
		}
		switch r.Action {
		case edgefw.ActionDeny:
			if len(paths) > 0 || other || len(ips) > 1 {
				continue
			}
			if len(ips) == 0 {
				closed4, closed6 = true, true
			} else if ips[0].Bits() == 0 {
				closed4, closed6 = closed4 || ips[0].Addr().Is4(), closed6 || ips[0].Addr().Is6()
			}
		case edgefw.ActionAllow:
			switch {
			case other || len(ips) > 1 || (len(ips) > 0 && len(paths) > 0) || len(paths) > 1:
				v.Custom = true
			case len(ips) == 1:
				v.Allowed = append(v.Allowed, ips[0])
				if r.Scope == "" {
					v.OtherAllowed++
				} else {
					v.Own = append(v.Own, ips[0])
				}
			case len(paths) == 1:
				v.OpenPaths = append(v.OpenPaths, paths[0])
			default:
				// Everyone still undecided is let through here.
				return RuleView{}
			}
		}
		if closed4 && closed6 {
			v.Closed = true
			return v
		}
	}
	return RuleView{}
}

// split sorts a rule's conditions into sources, paths and the rest, dropping the ones that always hold.
func split(r edgefw.Rule, host string) (ips []netip.Prefix, paths []string, other, applies bool) {
	for _, c := range r.Conditions {
		switch c.Field {
		case edgefw.FieldIP:
			p, err := trafficpolicy.ParseIPOrPrefix(c.Value)
			if err != nil || c.Op != edgefw.OpInCIDR {
				other = true
				continue
			}
			ips = append(ips, p)
		case edgefw.FieldPath:
			switch {
			case c.Op == edgefw.OpStartsWith && c.Value == "/", c.Op == edgefw.OpGlob && strings.Trim(c.Value, "*") == "":
			case c.Op == edgefw.OpStartsWith:
				paths = append(paths, c.Value+"*")
			default:
				paths = append(paths, c.Value)
			}
		case edgefw.FieldHost:
			hit, known := hostMatches(c, host)
			if known && !hit {
				return nil, nil, false, false
			}
			other = other || !known
		default:
			other = true
		}
	}
	return ips, paths, other, true
}

func hostMatches(c edgefw.Condition, host string) (hit, known bool) {
	switch c.Op {
	case edgefw.OpEquals:
		return strings.EqualFold(c.Value, host), true
	case edgefw.OpContains:
		return strings.Contains(host, strings.ToLower(c.Value)), true
	case edgefw.OpGlob:
		ok, err := path.Match(strings.ToLower(c.Value), host)
		return ok, err == nil
	}
	return false, false
}
