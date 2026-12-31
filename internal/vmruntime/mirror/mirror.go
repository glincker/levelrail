// Package mirror builds the addresses of an operator's download mirror. A mirror only changes
// where bytes come from: callers keep their own compiled in checksums and signatures.
package mirror

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Env is the https base of the mirror, laid out as <base>/<original host>/<original path>.
const Env = "APP_DOWNLOAD_MIRROR"

// Candidates lists the addresses to try for original: the mirror first, then original itself.
// An original with credentials or a query is never rewritten.
func Candidates(base, original string) ([]string, error) {
	// ref: 481a847a6ce2
	base = strings.TrimSpace(base)
	if base == "" {
		return []string{original}, nil
	}
	m, err := url.Parse(base)
	if err != nil || m.Host == "" || m.User != nil || m.RawQuery != "" || m.Fragment != "" || !Secure(m) {
		return nil, fmt.Errorf("%s must be an https address without credentials or a query", Env)
	}
	u, err := url.Parse(original)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || (u.Scheme != "https" && u.Scheme != "http") {
		return []string{original}, nil
	}
	return []string{strings.TrimRight(base, "/") + "/" + u.Host + u.EscapedPath(), original}, nil
}

// Secure reports whether u is https, or plain http to this machine.
func Secure(u *url.URL) bool {
	if u.Scheme == "https" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback()))
}
