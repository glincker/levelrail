package ingress

import (
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// forwardResponseOps is reverse_proxy's response header block.
type forwardResponseOps struct {
	Replace map[string][]headerReplacement `json:"replace,omitempty"`
}

type headerReplacement struct {
	SearchRegexp string `json:"search_regexp"`
	Replace      string `json:"replace"`
}

// bracketHost makes an IPv6 literal usable in a Host header or a URL.
func bracketHost(host string) string {
	// ref: e4b52102204c
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

// upstreamHostPort is the Host value a URL forwarder's target expects.
func upstreamHostPort(t trafficpolicy.ResolvedTarget) string {
	host := bracketHost(t.Host)
	if defaultPort(t) {
		return host
	}
	return host + ":" + t.Port
}

func defaultPort(t trafficpolicy.ResolvedTarget) bool {
	return (t.Scheme == "https" && t.Port == "443") || (t.Scheme == "http" && t.Port == "80")
}

// locationRewrite keeps an external target's redirects on the public domain.
// A Location for any other host, or outside the forwarded base path, is left as sent.
// The result is path only, so it is right behind a proxy that ends TLS too.
func locationRewrite(f trafficpolicy.Forwarder, t trafficpolicy.ResolvedTarget, base, strip string) *forwardResponseOps {
	// Dollar signs and braces in a path must not expand in the replacement.
	back := escapePlaceholders(strings.ReplaceAll(strip, "$", "$$"))

	anyScheme := "(?:https?:)?//"
	scheme, ports := anyScheme, "(?::443|:80)?"
	if t.Scheme == "http" {
		// A move to https stays as sent: hidden, the target would answer it again forever.
		scheme, ports = "(?:http:)?//", "(?::80)?"
	}
	origins := scheme + regexp.QuoteMeta(bracketHost(t.Host)) + ports
	if !defaultPort(t) {
		// The same port is the same listener, whatever scheme the target believes it has.
		origins = anyScheme + regexp.QuoteMeta(bracketHost(t.Host)) + ":" + regexp.QuoteMeta(t.Port)
	}
	if f.HostMode() == trafficpolicy.HostCustom && f.HostValue != "" {
		origins += "|" + scheme + regexp.QuoteMeta(f.HostValue) + ports
	}

	// Without a path in front, the rest must start with exactly one slash.
	tail, replace := `(?:\t*[/\\][/\\\t]*|([?#]|$))`, "/$1"
	if back != "" {
		tail, replace = `(/|\?|#|$)`, back+"$1"
	}
	under := regexp.QuoteMeta(base) + tail

	// Relative first: its output never matches the absolute rule after it.
	var ops []headerReplacement
	switch {
	case base != "":
		ops = append(ops, headerReplacement{SearchRegexp: "^" + under, Replace: replace})
	case back != "":
		ops = append(ops, headerReplacement{SearchRegexp: "^/([^/]|$)", Replace: back + "/$1"})
	}
	ops = append(ops, headerReplacement{SearchRegexp: "^(?i:" + origins + ")" + under, Replace: replace})
	return &forwardResponseOps{Replace: map[string][]headerReplacement{"Location": ops}}
}
