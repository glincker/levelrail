package vault

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Errors returned when the configured address fails the connection guard.
var (
	ErrBlockedAddress  = errors.New("vault address is link-local, metadata or private; for a Vault on a private or loopback address turn on the vault.allow_private_address setting")
	ErrRedirectBlocked = errors.New("vault redirected to another host or scheme")
	ErrInsecureAddress = errors.New("vault address must use https; plain http is only allowed to a loopback address, or to a private (RFC1918 or ULA) address with private addresses allowed")
)

// maxRedirects bounds same-host redirects; Vault itself only redirects standbys.
const maxRedirects = 3

// blockedIP always rejects link-local (cloud metadata), unspecified and multicast,
// and rejects loopback and private ranges unless the admin allowed them.
func blockedIP(ip net.IP, allowPrivate bool) bool {
	if alwaysBlockedRule(ip) != "" {
		return true
	}
	return !allowPrivate && (ip.IsPrivate() || ip.IsLoopback() || sharedSpace.Contains(ip))
}

// BlockedIP is the dial-time rule shared with the other secret backends.
func BlockedIP(ip net.IP, allowPrivate bool) bool { return blockedIP(ip, allowPrivate) }

// sharedSpace is 100.64.0.0/10, which IsPrivate misses; it stays reachable with private allowed
// because overlay networks hand out these addresses to self-hosted servers.
var sharedSpace = &net.IPNet{IP: net.IPv4(100, 64, 0, 0).To4(), Mask: net.CIDRMask(10, 32)}

// metadataIPs are metadata endpoints outside the link-local ranges.
var metadataIPs = []net.IP{net.ParseIP("100.100.100.200"), net.ParseIP("fd00:ec2::254")}

func isMetadataIP(ip net.IP) bool {
	for _, m := range metadataIPs {
		if m.Equal(ip) {
			return true
		}
	}
	return false
}

// alwaysBlockedRule names the never-allowed range ip falls in, "" when none.
func alwaysBlockedRule(ip net.IP) string {
	switch {
	case isMetadataIP(ip):
		return "cloud metadata address"
	case ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast():
		return "link-local (cloud metadata) range"
	case ip.IsUnspecified():
		return "unspecified address"
	case ip.IsMulticast():
		return "multicast range"
	}
	return ""
}

// metadataHosts are names that resolve to a cloud metadata service.
var metadataHosts = map[string]bool{"metadata.google.internal": true, "metadata": true, "instance-data": true}

// AddressRule reports the always-blocked rule a literal host hits, "" when the
// host passes. Names are only checked against metadata hosts: the dial-time
// guard still covers whatever a name resolves to.
func AddressRule(host string) string {
	host = strings.Trim(strings.ToLower(host), "[]")
	if metadataHosts[host] {
		return "cloud metadata host"
	}
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i]
	}
	if ip := net.ParseIP(host); ip != nil {
		return alwaysBlockedRule(ip)
	}
	return ""
}

// SchemeAllowed reports whether u may carry a secret: https always, plain http to loopback,
// and plain http to a private host only when allowPrivate is on (the dial check then
// confirms a hostname really resolves to a private address).
func SchemeAllowed(u *url.URL, allowPrivate bool) bool {
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme != "http" {
		return false
	}
	h := u.Hostname()
	ip := net.ParseIP(h)
	if h == "localhost" || (ip != nil && ip.IsLoopback()) {
		return true
	}
	if !allowPrivate {
		return false
	}
	return ip == nil || HTTPDialAllowed(ip)
}

// HTTPDialAllowed is the dial-time rule for plain http: loopback, RFC1918 or ULA only,
// never a metadata address that happens to sit in those ranges.
func HTTPDialAllowed(ip net.IP) bool {
	return !isMetadataIP(ip) && (ip.IsLoopback() || ip.IsPrivate())
}

// PlainHTTPWarning is the operator-facing warning for a plain http address off loopback, "" otherwise.
func PlainHTTPWarning(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" {
		return ""
	}
	h := u.Hostname()
	if ip := net.ParseIP(h); h == "localhost" || (ip != nil && ip.IsLoopback()) {
		return ""
	}
	return "plain http to " + h + ": tokens and secrets cross the network unencrypted; switch to https"
}

// warnedAddrs keeps the warn log to one line per address, since every resolve builds a client.
var warnedAddrs sync.Map

// LogPlainHTTP logs the plain http warning once per address at warn level.
func LogPlainHTTP(component, address string) {
	w := PlainHTTPWarning(address)
	if w == "" {
		return
	}
	if _, seen := warnedAddrs.LoadOrStore(component+"|"+address, struct{}{}); !seen {
		slog.Warn(component+": insecure plain http secret backend", slog.String("warning", w))
	}
}

// SameOriginRedirect refuses a redirect that leaves base's host or scheme, so custom
// token headers and a replayed body never reach another server.
func SameOriginRedirect(base *url.URL) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if req.URL.Host != base.Host || req.URL.Scheme != base.Scheme || len(via) > maxRedirects {
			return ErrRedirectBlocked
		}
		return nil
	}
}

// guardedClient checks the resolved IP at dial time, so DNS rebinding cannot
// bypass it, and refuses any redirect to another host or scheme.
func guardedClient(address string, allowPrivate bool, timeout time.Duration) (*http.Client, error) {
	base, err := url.Parse(address)
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return nil, fmt.Errorf("vault: invalid address")
	}
	if !SchemeAllowed(base, allowPrivate) {
		return nil, ErrInsecureAddress
	}
	plainHTTP := base.Scheme == "http"
	if plainHTTP {
		LogPlainHTTP("vault", address)
	}
	dialer := &net.Dialer{Timeout: timeout, Control: func(_, addr string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return err
		}
		ip := net.ParseIP(host)
		if ip == nil || blockedIP(ip, allowPrivate) {
			return ErrBlockedAddress
		}
		if plainHTTP && !HTTPDialAllowed(ip) {
			return ErrInsecureAddress
		}
		return nil
	}}
	// Proxy stays off so the dial check sees the real Vault address.
	transport := &http.Transport{Proxy: nil, DialContext: dialer.DialContext, TLSHandshakeTimeout: timeout, ResponseHeaderTimeout: timeout}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: SameOriginRedirect(base)}, nil
}
