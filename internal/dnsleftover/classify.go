// Package dnsleftover sorts a zone's address records by whether anything here
// still answers for them. It only reads values it is given and never guesses.
package dnsleftover

import (
	"net/netip"
	"slices"
	"strings"

	"golang.org/x/net/idna"

	"github.com/glincker/levelrail/internal/dnszones"
)

// Groups a record can fall in. Only GroupUnserved may be deleted.
const (
	GroupInUse         = "in_use"
	GroupUnserved      = "unserved"
	GroupMissingTarget = "missing_target"
	GroupElsewhere     = "elsewhere"
)

// Reason codes, translated by the dashboard.
const (
	ReasonUsed            = "used"
	ReasonAutomaticNames  = "automatic_names"
	ReasonReferenced      = "referenced"
	ReasonVerification    = "verification"
	ReasonNothingServes   = "nothing_serves"
	ReasonTargetMissing   = "target_missing"
	ReasonElsewhere       = "elsewhere"
	ReasonTunnel          = "tunnel"
	ReasonProviderManaged = "provider_managed"
	ReasonAddressUnknown  = "address_unknown"
	ReasonReleased        = "released_address"
)

const tunnelSuffix = ".cfargotunnel.com"

// Use is one host something here answers for. Host may be "*.base".
type Use struct {
	Kind string
	Host string
	App  string
}

// Input is everything Classify needs. The caller must fail rather than pass a partial list.
type Input struct {
	Zone    string
	Records []dnszones.RecordSet
	// Served are the hosts answered here.
	Served []Use
	// Bases are domains automatic host names are made under.
	Bases []string
	// Referenced are names that MX, SRV, NS, CNAME or alias records point to.
	Referenced map[string]bool
	PublicIPs  []netip.Addr
	// ReleasedIPs belonged to servers deleted here and are held by nothing live.
	ReleasedIPs []netip.Addr
}

// Item is the verdict for one A, AAAA or CNAME record.
type Item struct {
	Name   string
	FQDN   string
	Type   string
	Values []string
	Group  string
	Reason string
	Kind   string
	App    string
}

// Deletable reports whether the item may be offered for removal. A missing CNAME
// target is not: providers serve names their record API does not list.
func (i Item) Deletable() bool { return i.Group == GroupUnserved }

// Canonical is the form names are compared in: lower case, punycode, no final dot.
func Canonical(name string) string {
	// ref: 4058a3b72c3f
	n := dnszones.NormalizeDomain(name)
	if ascii, err := idna.ToASCII(n); err == nil {
		return ascii
	}
	return n
}

// PublicAddresses keeps the addresses that can identify this server from outside.
func PublicAddresses(in []string) []netip.Addr {
	var out []netip.Addr
	for _, s := range in {
		a, err := netip.ParseAddr(strings.TrimSpace(s))
		if err != nil {
			continue
		}
		a = a.Unmap()
		if a.IsGlobalUnicast() && !a.IsPrivate() && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// Targets returns the host names a record set of zone points at. A relative
// target is also read as a name under the zone, since some providers return it raw.
func Targets(rs dnszones.RecordSet, zone string) []string {
	zone = Canonical(zone)
	var out []string
	add := func(t string) {
		if t == "@" {
			t = zone
		}
		if t = Canonical(t); t == "" {
			return
		}
		out = append(out, t)
		if t != zone && !strings.HasSuffix(t, "."+zone) {
			out = append(out, t+"."+zone)
		}
	}
	if rs.Alias != nil {
		add(rs.Alias.DNSName)
	}
	for _, v := range rs.Values {
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		switch rs.Type {
		case "CNAME", "MX", "SRV", "NS", "ALIAS", "ANAME":
			add(f[len(f)-1])
		case "DNAME":
			// Every name under the target is reached through a DNAME.
			add(f[len(f)-1])
			add("*." + f[len(f)-1])
		case "HTTPS", "SVCB":
			if len(f) > 1 {
				add(f[1])
			}
		}
	}
	return out
}

// Classify sorts every non apex A, AAAA and CNAME record.
func Classify(in Input) []Item {
	zone := Canonical(in.Zone)
	var out []Item
	for _, rs := range in.Records {
		if rs.Type != "A" && rs.Type != "AAAA" && rs.Type != "CNAME" {
			continue
		}
		rel := dnszones.RelativeName(rs.Name, zone)
		if rel == dnszones.Apex {
			continue
		}
		it := Item{Name: rel, FQDN: Canonical(dnszones.FQDN(rs.Name, in.Zone)), Type: rs.Type, Values: slices.Clone(rs.Values)}
		it.Group, it.Reason, it.Kind, it.App = verdict(in, zone, it.FQDN, rs)
		out = append(out, it)
	}
	slices.SortFunc(out, func(a, b Item) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Type, b.Type)
	})
	return out
}

// verdict returns group, reason, use kind and app.
func verdict(in Input, zone, fqdn string, rs dnszones.RecordSet) (string, string, string, string) {
	if u, ok := findUse(in.Served, fqdn); ok {
		return GroupInUse, ReasonUsed, u.Kind, u.App
	}
	for _, b := range in.Bases {
		// Any name under an automatic base may be made again, whatever the app state.
		b = strings.TrimPrefix(Canonical(b), "*.")
		if b != "" && (fqdn == b || strings.HasSuffix(fqdn, "."+b)) {
			return GroupInUse, ReasonAutomaticNames, "", ""
		}
	}
	for name := range in.Referenced {
		if covers(fqdn, name) {
			return GroupInUse, ReasonReferenced, "", ""
		}
	}
	if rs.Alias != nil || rs.SetIdentifier != "" || (rs.Routing != "" && rs.Routing != dnszones.RoutingSimple) {
		return GroupElsewhere, ReasonProviderManaged, "", ""
	}
	// Underscore names are ownership and certificate proofs, not services.
	if strings.HasPrefix(fqdn, "_") || strings.Contains(fqdn, "._") {
		return GroupElsewhere, ReasonVerification, "", ""
	}
	if len(rs.Values) == 0 {
		return GroupElsewhere, ReasonElsewhere, "", ""
	}
	if rs.Type == "CNAME" {
		g, r := cnameVerdict(in, zone, Canonical(rs.Values[0]))
		return g, r, "", ""
	}
	// The provider can hand a released address to a stranger. Every value must be one.
	if allHere(in.ReleasedIPs, rs.Values) {
		return GroupUnserved, ReasonReleased, "", ""
	}
	if len(in.PublicIPs) == 0 {
		return GroupElsewhere, ReasonAddressUnknown, "", ""
	}
	if !allHere(in.PublicIPs, rs.Values) {
		return GroupElsewhere, ReasonElsewhere, "", ""
	}
	return GroupUnserved, ReasonNothingServes, "", ""
}

func cnameVerdict(in Input, zone, target string) (string, string) {
	if strings.HasSuffix(target, tunnelSuffix) {
		return GroupElsewhere, ReasonTunnel
	}
	inZone := target == zone || strings.HasSuffix(target, "."+zone)
	if inZone && target != zone && !resolvesInZone(in.Records, zone, target) {
		return GroupMissingTarget, ReasonTargetMissing
	}
	// A served host can be somebody else's server (a mail relay, a bucket), so only
	// a target in this zone whose addresses are all ours counts.
	pointsHere := inZone && allTargetHere(in, zone, target)
	switch {
	case inZone && len(in.PublicIPs) == 0:
		return GroupElsewhere, ReasonAddressUnknown
	case !pointsHere:
		return GroupElsewhere, ReasonElsewhere
	}
	return GroupUnserved, ReasonNothingServes
}

// allTargetHere reports whether target has address records and every one is ours.
func allTargetHere(in Input, zone, target string) bool {
	found := false
	for _, rs := range in.Records {
		if (rs.Type != "A" && rs.Type != "AAAA") || Canonical(dnszones.FQDN(rs.Name, zone)) != target {
			continue
		}
		if !allHere(in.PublicIPs, rs.Values) {
			return false
		}
		found = true
	}
	return found
}

// resolvesInZone reports whether the zone can answer for target: its own
// records, a wildcard above it, or a delegation that moves it elsewhere.
func resolvesInZone(records []dnszones.RecordSet, zone, target string) bool {
	for _, rs := range records {
		n := dnszones.FQDN(rs.Name, zone)
		switch {
		case n == target, covers(n, target), strings.HasSuffix(n, "."+target):
			return true
		case rs.Type == "NS" && n != zone && strings.HasSuffix(target, "."+n):
			return true
		}
	}
	return false
}

func allHere(ips []netip.Addr, values []string) bool {
	if len(values) == 0 {
		return false
	}
	for _, v := range values {
		a, err := netip.ParseAddr(strings.TrimSpace(v))
		if err != nil || !slices.Contains(ips, a.Unmap()) {
			return false
		}
	}
	return true
}

// covers reports whether a record named fqdn answers for host, in either wildcard direction.
func covers(fqdn, host string) bool {
	if fqdn == host {
		return true
	}
	if base, ok := strings.CutPrefix(host, "*."); ok && strings.HasSuffix(fqdn, "."+base) {
		return true
	}
	if base, ok := strings.CutPrefix(fqdn, "*."); ok && strings.HasSuffix(host, "."+base) {
		return true
	}
	return false
}

func findUse(uses []Use, fqdn string) (Use, bool) {
	for _, u := range uses {
		if covers(fqdn, Canonical(u.Host)) {
			return u, true
		}
	}
	return Use{}, false
}
