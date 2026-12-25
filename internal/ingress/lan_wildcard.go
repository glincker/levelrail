package ingress

import (
	"net/http"
	"slices"
	"strings"
)

// UnderLANDomain reports whether host is the LAN domain or a name below it.
func UnderLANDomain(host, domain string) bool {
	// ref: 6532d450150a
	host, domain = strings.ToLower(strings.TrimSuffix(host, ".")), strings.ToLower(strings.Trim(domain, "."))
	return domain != "" && (host == domain || strings.HasSuffix(host, "."+domain))
}

// lanSubjects folds every host one label under the LAN domain into one wildcard
// subject, so any number of apps need one order. Other hosts under the domain are
// returned in perHost: they resolve to a private address, which only DNS-01 can validate.
// With no domain or no DNS-01 provider, hosts is returned unchanged.
func lanSubjects(hosts []string, domain string, hasDNS bool) (subjects, perHost []string) {
	domain = strings.ToLower(strings.Trim(domain, "."))
	if domain == "" || !hasDNS {
		return hosts, nil
	}
	wild := "*." + domain
	subjects = make([]string, 0, len(hosts)+1)
	haveWild := false
	for _, h := range hosts {
		lh := strings.ToLower(h)
		switch {
		case lh == wild:
			haveWild = true
		case oneLabelUnder(lh, domain):
			continue
		case UnderLANDomain(lh, domain):
			perHost = append(perHost, h)
		}
		subjects = append(subjects, h)
	}
	if !haveWild {
		subjects = append(subjects, wild)
	}
	return subjects, perHost
}

// lanOnlyRoute refuses visitors from outside the local network on every .local host.
// Anyone can send that host name to a public address, so the name alone protects nothing.
// Both the peer and the visitor behind a trusted proxy have to be private.
func lanOnlyRoute(hosts []string) (Route, bool) {
	var local []string
	for _, h := range hosts {
		if UnderLANDomain(h, "local") {
			local = append(local, strings.ToLower(h))
		}
	}
	if len(local) == 0 {
		return Route{}, false
	}
	// Caddy refuses a matcher that lists a host twice.
	slices.Sort(local)
	near := &ClientIPMatcher{Ranges: privateRanges}
	return Route{
		Match:  []Matcher{{Host: slices.Compact(local), Not: []Matcher{{RemoteIP: near, ClientIP: near}}}},
		Handle: []any{NewErrorPageResponse(http.StatusForbidden, "This address works only on the local network.")},
	}, true
}
