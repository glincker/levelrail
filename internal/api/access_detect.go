package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	accessFieldDashboardURL = "dashboard_url"
	accessFieldPrimary      = "primary_domain"
	accessFieldAppsBase     = "apps_base_domain"

	// A parent domain is only "common" once more than one app shares it.
	minAppsForBaseDomain = 2

	accessNoteSignInFirst = "open the dashboard over https at the detected host to set the dashboard URL, so sign-in there is proven first"
	accessNotePasskeys    = "passkeys registered on the old dashboard address will not work on the new one"
)

// accessFacts is everything the domain suggestion is derived from.
type accessFacts struct {
	// internalSuffixes is the live ingress.internal_suffixes list.
	internalSuffixes []string
	// requestHost is set only for a root caller; it is the host they reached the dashboard on.
	requestHost string
	viaTunnel   bool
	httpsOK     bool
	// requestHostServed means the tunnel or DNS shows requestHost leads to this server.
	requestHostServed bool

	tunnelHosts []string
	appDomains  []store.ServiceDomain
	// claimed holds hosts already routed to something other than the dashboard.
	claimed map[string]bool

	dashboardURL string
	primary      string
	appsBase     string
}

type accessChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
	Why   string `json:"why"`
}

type accessSuggestion struct {
	ID        string         `json:"id"`
	Changes   []accessChange `json:"changes"`
	Notes     []string       `json:"notes"`
	Dismissed bool           `json:"dismissed"`
}

// publicName reports a real domain name: not an IP, local name or wildcard DNS service host.
func publicName(h string, internal ...string) bool {
	// ref: d5d8e7f55bdf
	h = strings.ToLower(h)
	if !ingress.ACMEIssuable(h, internal...) || strings.Contains(h, "*") {
		return false
	}
	return !wildcardDNSServiceHost(h)
}

// wildcardDNSServiceHost reports a name under a service such as nip.io that maps any IP to a name.
func wildcardDNSServiceHost(h string) bool {
	for _, p := range ingress.DNSProviders() {
		if p.Suffix != "" && (h == strings.TrimPrefix(p.Suffix, ".") || strings.HasSuffix(h, "."+strings.TrimPrefix(p.Suffix, "."))) {
			return true
		}
	}
	return false
}

// accessDomainProblem says why d cannot be the domain the server is reached on, "" when it can.
func (rt *Router) accessDomainProblem(ctx context.Context, d string) string {
	switch {
	case net.ParseIP(strings.Trim(d, "[]")) != nil:
		return "domain must be a name, not an IP address: choose the IP access mode to use the address"
	case strings.Contains(d, "*"):
		return "domain must be one host name, not a wildcard such as *.example.com"
	case validateHostname(d) != nil:
		return "domain " + d + " is not a valid host name, for example levelrail.example.com or levelrail.corp"
	case wildcardDNSServiceHost(d):
		return "domain must not be a wildcard DNS service host such as nip.io or sslip.io: use your own domain, or the IP access mode"
	case publicName(d, rt.internalSuffixes(ctx)...):
		return ""
	case !rt.localNameRefused(ctx, d):
		return ""
	}
	return localNameRefusedMessage(d)
}

func localNameRefusedMessage(d string) string {
	return "domain " + d + " is a local name: turn on the ingress.allow_local_domains setting, or upload an own certificate that covers it"
}

// localNameRefused reports a private name that ingress.allow_local_domains turns
// away, unless an active uploaded certificate covers it.
func (rt *Router) localNameRefused(ctx context.Context, d string) bool {
	if publicName(d, rt.internalSuffixes(ctx)...) || rt.runtimeSettings.Bool(ctx, runtimesettings.KeyIngressAllowLocalDomains) {
		return false
	}
	return !rt.libraryCoversName(ctx, d)
}

// libraryCoversName matches any name, known host or not, against the served library.
func (rt *Router) libraryCoversName(ctx context.Context, d string) bool {
	s, ok := rt.domainTLSCert.(tlsLibraryStore)
	if !ok {
		return false
	}
	lib, err := rt.tlsLibraryMatchable(ctx, s)
	if err != nil {
		return false
	}
	_, covered := ingress.SelectLibraryCert(tlsLibraryHostName(d), false, lib)
	return covered
}

func urlHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return comparableHost(u.Host)
}

// dashboardHostCandidate prefers the host the operator is on, else the only tunnel hostname that no app claims.
func dashboardHostCandidate(f accessFacts) (host, why string) {
	if f.requestHostServed && publicName(f.requestHost, f.internalSuffixes...) && !f.claimed[f.requestHost] {
		if f.viaTunnel {
			return f.requestHost, "you are signed in to the dashboard at this host through the Cloudflare tunnel"
		}
		return f.requestHost, "you are signed in to the dashboard at this host"
	}
	var free []string
	for _, h := range f.tunnelHosts {
		if publicName(h, f.internalSuffixes...) && !f.claimed[h] {
			free = append(free, h)
		}
	}
	if len(free) == 1 {
		return free[0], "the Cloudflare tunnel routes this hostname to this server and no app uses it"
	}
	return "", ""
}

// commonAppsBase is the parent domain most apps already share.
func commonAppsBase(domains []store.ServiceDomain, internal ...string) (base string, apps int) {
	byParent := map[string]map[string]bool{}
	for _, d := range domains {
		host := comparableHost(d.Domain)
		_, parent, found := strings.Cut(host, ".")
		if !found || !publicName(host, internal...) || !publicName(parent, internal...) {
			continue
		}
		if _, err := publicsuffix.EffectiveTLDPlusOne(parent); err != nil {
			continue
		}
		if byParent[parent] == nil {
			byParent[parent] = map[string]bool{}
		}
		byParent[parent][d.ServiceName] = true
	}
	for parent, names := range byParent {
		n := len(names)
		if n >= minAppsForBaseDomain && (n > apps || (n == apps && parent < base)) {
			base, apps = parent, n
		}
	}
	return base, apps
}

// suggestAccess derives the domain defaults that would improve on what is saved.
func suggestAccess(f accessFacts) accessSuggestion {
	s := accessSuggestion{Changes: []accessChange{}, Notes: []string{}}
	host, why := dashboardHostCandidate(f)
	if host != "" {
		if cur := urlHost(f.dashboardURL); cur == "" || !publicName(cur, f.internalSuffixes...) {
			// The saved URL turns on refusal of plain HTTP sign-in, so https must already work.
			if f.httpsOK {
				s.Changes = append(s.Changes, accessChange{Field: accessFieldDashboardURL, From: f.dashboardURL, To: "https://" + host, Why: why})
				if f.dashboardURL != "" {
					s.Notes = append(s.Notes, accessNotePasskeys)
				}
			} else {
				s.Notes = append(s.Notes, accessNoteSignInFirst)
			}
		}
		onCurrentPrimary := f.primary != "" && f.requestHost == comparableHost(f.primary)
		if !publicName(f.primary, f.internalSuffixes...) && !onCurrentPrimary {
			s.Changes = append(s.Changes, accessChange{Field: accessFieldPrimary, From: f.primary, To: host, Why: why})
		}
	}
	if f.appsBase == "" {
		if base, n := commonAppsBase(f.appDomains, f.internalSuffixes...); base != "" && !f.claimed[base] {
			s.Changes = append(s.Changes, accessChange{
				Field: accessFieldAppsBase, From: "", To: base,
				Why: strconv.Itoa(n) + " apps already use hostnames under this domain, new apps would get one too",
			})
		}
	}
	s.ID = accessSuggestionID(s.Changes)
	return s
}

func accessSuggestionID(changes []accessChange) string {
	if len(changes) == 0 {
		return ""
	}
	parts := make([]string, 0, len(changes))
	for _, c := range changes {
		parts = append(parts, c.Field+"="+c.To)
	}
	slices.Sort(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, ";")))
	return hex.EncodeToString(sum[:6])
}
