package appreach

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// Preset is one of the access choices offered per app.
type Preset string

// Access presets.
const (
	PresetPublic    Preset = "public"
	PresetLocal     Preset = "local"
	PresetAddresses Preset = "addresses"
	PresetLogin     Preset = "login"
)

// Valid reports whether p is a known preset.
func (p Preset) Valid() bool {
	return p == PresetPublic || p == PresetLocal || p == PresetAddresses || p == PresetLogin
}

// Restricts reports whether p limits visitors by address.
func (p Preset) Restricts() bool { return p == PresetLocal || p == PresetAddresses }

const (
	maxAddresses = 50
	maxOpenPaths = 10
	maxPathLen   = 200
)

const (
	rulePrefix    = "Access preset: "
	localRuleName = rulePrefix + "allow local network "
)

// localPrefixes are the ranges "local network only" lets in. Loopback and Docker's default range are
// left out, because visitors through a tunnel or a proxy on this server arrive from there.
func localPrefixes() []netip.Prefix {
	out := make([]netip.Prefix, 0, 5)
	for _, s := range []string{"10.0.0.0/8", "192.168.0.0/16", "169.254.0.0/16", "fc00::/7", "fe80::/10"} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

// Note marks the rules a preset owns for app; the rule list shows it, so it reads as a sentence.
func Note(app string) string {
	return edgefw.AccessPresetNote + app + ". Change it on the app's Network page."
}

// Spec is one requested address restriction. A zero Spec removes the restriction.
type Spec struct {
	Preset    Preset
	Addresses []netip.Prefix
	// OpenPaths stay reachable for everyone; a trailing * matches everything below.
	OpenPaths []string
	// Containers are the container networks on this server, which the local preset leaves out.
	Containers []netip.Prefix
}

func (s Spec) local() []netip.Prefix {
	var out []netip.Prefix
	if s.Preset == PresetLocal {
		for _, p := range localPrefixes() {
			out = append(out, without(p, s.Containers)...)
		}
	}
	return out
}

// without splits p into the ranges that share nothing with cut.
func without(p netip.Prefix, cut []netip.Prefix) []netip.Prefix {
	if coversPrefix(cut, p) {
		return nil
	}
	if !slices.ContainsFunc(cut, p.Overlaps) {
		return []netip.Prefix{p}
	}
	bits := p.Bits()
	raw := p.Addr().AsSlice()
	raw[bits/8] |= 0x80 >> (bits % 8)
	upper, _ := netip.AddrFromSlice(raw)
	return append(without(netip.PrefixFrom(p.Addr(), bits+1), cut), without(netip.PrefixFrom(upper, bits+1), cut)...)
}

// Allowed is every source the spec lets in.
func (s Spec) Allowed() []netip.Prefix {
	out := s.local()
	for _, p := range s.Addresses {
		if s.Preset.Restricts() && !coversPrefix(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// Covers reports whether one of the prefixes contains ip.
func Covers(list []netip.Prefix, ip netip.Addr) bool {
	ip = ip.Unmap()
	return slices.ContainsFunc(list, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// coversPrefix reports whether one of the prefixes contains all of p.
func coversPrefix(list []netip.Prefix, p netip.Prefix) bool {
	return slices.ContainsFunc(list, func(l netip.Prefix) bool { return l.Bits() <= p.Bits() && l.Contains(p.Addr()) })
}

// ParseAddresses validates and normalises addresses and CIDR ranges.
func ParseAddresses(raw []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, s := range raw {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		p, err := trafficpolicy.ParseIPOrPrefix(s)
		if err != nil {
			return nil, fmt.Errorf("%q is not an IP address or CIDR range", s)
		}
		if p.Bits() == 0 {
			return nil, fmt.Errorf("%q covers every address, choose public instead", s)
		}
		if p = p.Masked(); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) > maxAddresses {
		return nil, fmt.Errorf("at most %d addresses", maxAddresses)
	}
	return out, nil
}

// ParseOpenPaths validates the paths that stay open. The path is matched as sent, so dots are refused.
func ParseOpenPaths(raw []string) ([]string, error) {
	var out []string
	for _, s := range raw {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		base := strings.TrimSuffix(s, "*")
		switch {
		case !strings.HasPrefix(s, "/") || len(s) > maxPathLen:
			return nil, fmt.Errorf("path %q must start with / and be at most %d characters", s, maxPathLen)
		case strings.Trim(base, "/") == "":
			return nil, errors.New("an open path must name one part of the site, not all of it")
		case strings.Contains(s, "..") || strings.ContainsAny(base, "*?#\\"):
			return nil, fmt.Errorf("path %q may only use * at the end", s)
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if len(out) > maxOpenPaths {
		return nil, fmt.Errorf("at most %d open paths", maxOpenPaths)
	}
	return out, nil
}

// Rules renders the spec for one host. They are created in this order and evaluated in it.
func (s Spec) Rules(app, host string) []edgefw.Rule {
	if !s.Preset.Restricts() {
		return nil
	}
	rule := func(name string, a edgefw.Action, c edgefw.Condition) edgefw.Rule {
		return edgefw.Rule{Name: name, Note: Note(app), Scope: host, Enabled: true, Action: a, Conditions: []edgefw.Condition{c}}
	}
	var out []edgefw.Rule
	local := len(s.local())
	for i, p := range s.Allowed() {
		name := rulePrefix + "allow "
		if i < local {
			name = localRuleName
		}
		out = append(out, rule(name+p.String(), edgefw.ActionAllow, edgefw.Condition{Field: edgefw.FieldIP, Op: edgefw.OpInCIDR, Value: p.String()}))
	}
	if len(s.OpenPaths) > 0 {
		// An app may resolve /open/../private itself, so such a path never counts as open.
		out = append(out, rule(rulePrefix+"block paths with dots", edgefw.ActionDeny, edgefw.Condition{Field: edgefw.FieldPath, Op: edgefw.OpContains, Value: ".."}))
	}
	for _, p := range s.OpenPaths {
		c := edgefw.Condition{Field: edgefw.FieldPath, Op: edgefw.OpEquals, Value: p}
		if base, ok := strings.CutSuffix(p, "*"); ok {
			c.Op, c.Value = edgefw.OpStartsWith, base
		}
		out = append(out, rule(rulePrefix+"keep a path open", edgefw.ActionAllow, c))
	}
	// The glob also matches an empty path, which starts_with / would let through.
	return append(out, rule(rulePrefix+"block everyone else", edgefw.ActionDeny, edgefw.Condition{Field: edgefw.FieldPath, Op: edgefw.OpGlob, Value: "*"}))
}

// Changes is the rule edit that moves an app to a spec: create first, then delete, each in order,
// so the old restriction holds until the new one does.
type Changes struct {
	Create []edgefw.Rule
	Delete []edgefw.Rule
}

// Diff compares the rules app's preset owns with what spec needs on hosts.
func Diff(existing []edgefw.Rule, app string, hosts []string, spec Spec) Changes {
	var want []edgefw.Rule
	for _, h := range hosts {
		want = append(want, spec.Rules(app, h)...)
	}
	own := Owned(existing, app)
	if slices.EqualFunc(own, want, sameRule) {
		return Changes{}
	}
	// The old closing deny goes first: a run cut short then never leaves the new addresses blocked.
	slices.SortStableFunc(own, func(a, b edgefw.Rule) int { return deleteRank(a) - deleteRank(b) })
	return Changes{Create: want, Delete: own}
}

func deleteRank(r edgefw.Rule) int {
	switch {
	case r.Action != edgefw.ActionDeny:
		return 1
	case len(r.Conditions) == 1 && r.Conditions[0].Op == edgefw.OpGlob:
		return 0
	}
	return 2
}

func sameRule(a, b edgefw.Rule) bool {
	return a.Enabled == b.Enabled && a.Scope == b.Scope && a.Action == b.Action && slices.Equal(a.Conditions, b.Conditions)
}

// Owned returns the rules app's preset created.
func Owned(rules []edgefw.Rule, app string) []edgefw.Rule {
	var out []edgefw.Rule
	for _, r := range rules {
		if r.Note == Note(app) {
			out = append(out, r)
		}
	}
	return out
}

// Current reads the active preset back from its rules, so there is no second copy to drift.
func Current(rules []edgefw.Rule, app string) Spec {
	var s Spec
	var closed, local bool
	seen := map[netip.Prefix]bool{}
	for _, r := range Owned(rules, app) {
		if !r.Enabled || len(r.Conditions) != 1 {
			continue
		}
		c := r.Conditions[0]
		switch {
		case r.Action == edgefw.ActionDeny && c.Op == edgefw.OpGlob:
			closed = true
		case r.Action == edgefw.ActionAllow && c.Field == edgefw.FieldIP:
			p, err := trafficpolicy.ParseIPOrPrefix(c.Value)
			if err != nil || seen[p] {
				continue
			}
			seen[p] = true
			if strings.HasPrefix(r.Name, localRuleName) {
				local = true
			} else {
				s.Addresses = append(s.Addresses, p)
			}
		case r.Action == edgefw.ActionAllow && c.Field == edgefw.FieldPath:
			p := c.Value
			if c.Op == edgefw.OpStartsWith {
				p += "*"
			}
			if !slices.Contains(s.OpenPaths, p) {
				s.OpenPaths = append(s.OpenPaths, p)
			}
		}
	}
	if !closed {
		return Spec{}
	}
	s.Preset = PresetAddresses
	if local {
		s.Preset = PresetLocal
	}
	return s
}
