package ingress

import (
	"sort"
	"strings"
	"time"
)

// LibraryCert is one served own certificate from the library: the active
// version's names and PEM, resolved fresh every reconcile pass.
type LibraryCert struct {
	ID       string
	Name     string
	Version  int
	SANs     []string
	NotAfter time.Time
	CertPEM  string
	KeyPEM   string
}

// Tag is the load_pem tag SNI policies use to pin this certificate.
func (l LibraryCert) Tag() string { return "levelrail-library-" + l.ID }

// Coverage levels, best first, matching the order the TLS cache looks names up.
const (
	coverNone = iota
	coverWildcard
	coverExact
)

// CoverLevel says how one certificate name covers host: an exact name, a
// wildcard for exactly one label below it (never the apex), or not at all.
func CoverLevel(san, host string) int {
	// ref: 6166b9cfc4be
	san, host = strings.ToLower(strings.TrimSuffix(san, ".")), strings.ToLower(strings.TrimSuffix(host, "."))
	if san == "" || host == "" {
		return coverNone
	}
	if san == host {
		return coverExact
	}
	base, ok := strings.CutPrefix(san, "*.")
	if !ok || strings.HasPrefix(host, "*.") {
		return coverNone
	}
	label, rest, found := strings.Cut(host, ".")
	if !found || label == "" || rest != base {
		return coverNone
	}
	return coverWildcard
}

// Covers reports whether any of sans covers host.
func Covers(sans []string, host string) bool { return bestCover(sans, host) != coverNone }

func bestCover(sans []string, host string) int {
	best := coverNone
	for _, s := range sans {
		best = max(best, CoverLevel(s, host))
	}
	return best
}

// SelectLibraryCert picks the library certificate that serves host: none when
// the host has its own per-app upload, else an exact name over a wildcard, then
// the latest expiry, then the lowest id so the choice is stable.
func SelectLibraryCert(host string, hasPerAppUpload bool, lib []LibraryCert) (LibraryCert, bool) {
	if hasPerAppUpload {
		return LibraryCert{}, false
	}
	var best LibraryCert
	bestLevel := coverNone
	for _, c := range lib {
		lvl := bestCover(c.SANs, host)
		if lvl == coverNone {
			continue
		}
		if bestLevel == coverNone || lvl > bestLevel ||
			(lvl == bestLevel && (c.NotAfter.After(best.NotAfter) || (c.NotAfter.Equal(best.NotAfter) && c.ID < best.ID))) {
			best, bestLevel = c, lvl
		}
	}
	return best, bestLevel != coverNone
}

// LibraryImpact is what adding or replacing one certificate changes for known hosts.
type LibraryImpact struct {
	NewlyCovered []string          `json:"newly_covered"`
	Shadowed     []string          `json:"shadowed_by_app_upload"`
	Conflicts    []LibraryConflict `json:"conflicts"`
	// NoLongerCovered are hosts the replaced certificate serves that no library certificate would.
	NoLongerCovered []string `json:"no_longer_covered"`
	// MovesToAutomatic are the lost hosts automatic issuance can take over.
	MovesToAutomatic []string `json:"moves_to_automatic"`
	// Changes are hosts that stay covered but get a different issuer or chain.
	Changes []LibraryHostChange `json:"chain_or_issuer_changes"`
}

// LibraryHostChange is one host whose served issuer or chain a swap changes.
type LibraryHostChange struct {
	Host         string `json:"host"`
	CertID       string `json:"cert_id"`
	FromIssuer   string `json:"from_issuer"`
	ToIssuer     string `json:"to_issuer"`
	ChainChanged bool   `json:"chain_changed"`
}

// LibraryConflict names a host another library certificate covers at the same level.
type LibraryConflict struct {
	Host   string `json:"host"`
	CertID string `json:"cert_id"`
	Wins   bool   `json:"wins"`
}

// ImpactOf reports, for cand against hosts, the hosts it starts to serve, the
// ones a per-app upload keeps, and same-level overlaps with other library certs.
func ImpactOf(cand LibraryCert, hosts []string, perApp map[string]bool, others []LibraryCert) LibraryImpact {
	out := LibraryImpact{NewlyCovered: []string{}, Shadowed: []string{}, Conflicts: []LibraryConflict{}, NoLongerCovered: []string{}}
	rest := make([]LibraryCert, 0, len(others))
	for _, o := range others {
		if o.ID != cand.ID {
			rest = append(rest, o)
		}
	}
	for _, h := range hosts {
		lvl := bestCover(cand.SANs, h)
		if lvl == coverNone {
			own := perApp[strings.ToLower(h)]
			if cur, ok := SelectLibraryCert(h, own, others); ok && cur.ID == cand.ID {
				if _, still := SelectLibraryCert(h, own, rest); !still {
					out.NoLongerCovered = append(out.NoLongerCovered, h)
				}
			}
			continue
		}
		if perApp[strings.ToLower(h)] {
			out.Shadowed = append(out.Shadowed, h)
			continue
		}
		if _, ok := SelectLibraryCert(h, false, rest); !ok {
			out.NewlyCovered = append(out.NewlyCovered, h)
		}
		win, _ := SelectLibraryCert(h, false, append(slicesClone(rest), cand))
		for _, o := range rest {
			if bestCover(o.SANs, h) == lvl {
				out.Conflicts = append(out.Conflicts, LibraryConflict{Host: h, CertID: o.ID, Wins: win.ID == cand.ID})
			}
		}
	}
	return out
}

func slicesClone(in []LibraryCert) []LibraryCert { return append([]LibraryCert(nil), in...) }

// tlsLibraryPlan is the per-host outcome of one config build.
type tlsLibraryPlan struct {
	// assigned maps each host a library certificate serves to that certificate.
	assigned map[string]LibraryCert
	// pinned maps a host to the tag it must be served with: every library host,
	// and any upload host other loaded certificates would compete for.
	pinned map[string]string
}

// planTLSLibrary assigns hosts to library certificates and pins them, plus any
// upload host where the TLS cache could pick a different loaded certificate.
func planTLSLibrary(hosts []string, perApp []TLSCertificateOverride, lib []LibraryCert) tlsLibraryPlan {
	plan := tlsLibraryPlan{assigned: map[string]LibraryCert{}, pinned: map[string]string{}}
	type loaded struct {
		tag   string
		names []string
	}
	perAppHost := make(map[string]bool, len(perApp))
	all := make([]loaded, 0, len(perApp)+len(lib))
	for _, o := range perApp {
		h := strings.ToLower(o.Host)
		perAppHost[h] = true
		names := []string{h}
		if certs := parseCertBlocks(o.CertPEM); len(certs) > 0 {
			if n := LibraryCertNames(certs[0]); len(n) > 0 {
				names = n
			}
		}
		all = append(all, loaded{tag: o.Host, names: names})
	}
	for _, c := range lib {
		all = append(all, loaded{tag: c.Tag(), names: c.SANs})
	}
	winners := make(map[string]string, len(hosts))
	for _, h := range hosts {
		lh := strings.ToLower(h)
		winner := ""
		if perAppHost[lh] {
			winner = h
		} else if c, ok := SelectLibraryCert(lh, false, lib); ok {
			plan.assigned[h] = c
			winner = c.Tag()
		}
		if winner == "" {
			continue
		}
		// The cache tries the exact name first and a wildcard only when none matches.
		natural := map[int][]string{}
		for _, l := range all {
			if lvl := bestCover(l.names, lh); lvl != coverNone {
				natural[lvl] = append(natural[lvl], l.tag)
			}
		}
		set := natural[coverExact]
		if len(set) == 0 {
			set = natural[coverWildcard]
		}
		winners[h] = winner
		// Library hosts are always pinned so the served certificate never depends on cache order.
		if _, lib := plan.assigned[h]; lib || len(set) != 1 || set[0] != winner {
			plan.pinned[h] = winner
		}
	}
	// A pinned wildcard SNI also matches the names one label below it, so those
	// get their own earlier policy: their winner's tag, or no pin at all.
	for w := range plan.pinned {
		if !strings.HasPrefix(w, "*.") {
			continue
		}
		for _, h := range hosts {
			if _, done := plan.pinned[h]; !done && CoverLevel(w, h) == coverWildcard {
				plan.pinned[h] = winners[h]
			}
		}
	}
	return plan
}

// sniPolicies builds one SNI matched policy per pinned tag, exact names before
// wildcard ones because the first matching policy wins, copying the hardening
// fields from base so a pinned host never gets weaker TLS than the rest.
func sniPolicies(pinned map[string]string, base TLSConnectionPolicy) []TLSConnectionPolicy {
	type key struct {
		wildcard bool
		tag      string
	}
	groups := map[key][]string{}
	for host, tag := range pinned {
		k := key{wildcard: strings.HasPrefix(host, "*."), tag: tag}
		groups[k] = append(groups[k], host)
	}
	keys := make([]key, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].wildcard != keys[j].wildcard {
			return !keys[i].wildcard
		}
		return keys[i].tag < keys[j].tag
	})
	out := make([]TLSConnectionPolicy, 0, len(keys))
	for _, k := range keys {
		hosts := groups[k]
		sort.Strings(hosts)
		p := base
		p.Match = &TLSPolicyMatch{SNI: hosts}
		if k.tag != "" {
			p.CertSelection = &TLSCertSelection{AnyTag: []string{k.tag}}
		}
		out = append(out, p)
	}
	return out
}
