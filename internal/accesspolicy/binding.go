package accesspolicy

import (
	"net/netip"
	"strings"
)

// Binding modes for the sessions.binding runtime setting.
const (
	BindingOff     = "off"
	BindingWarn    = "warn"
	BindingRequire = "require"
)

// SessionRebindRequired is the API error code when require mode ends a session.
const SessionRebindRequired Verdict = "session_rebind_required"

// Why a request no longer matches the fingerprint stored at sign-in.
const (
	BindingSame           = ""
	BindingNetworkChanged = "network_changed"
	BindingBrowserChanged = "browser_changed"
	BindingBothChanged    = "network_and_browser_changed"
)

// Fingerprint is the coarse client identity bound to a session: browser
// family with its major version, and the network prefix. It never holds a
// full address or a full user agent.
type Fingerprint struct {
	Family  string
	Major   string
	Network string
}

// bindingUAOrder lists user agent tokens most specific first, because Chrome
// based browsers also announce Chrome and Safari.
var bindingUAOrder = []struct{ token, family string }{
	{"edg/", "edge"}, {"edga/", "edge"}, {"edgios/", "edge"}, {"opr/", "opera"},
	{"firefox/", "firefox"}, {"fxios/", "firefox"}, {"crios/", "chrome"}, {"chrome/", "chrome"},
	{"curl/", "curl"}, {"levelrail-cli/", "levelrail-cli"},
}

// NewFingerprint derives the coarse fingerprint: IPv4 /24 or IPv6 /48 for the network.
func NewFingerprint(userAgent string, addr netip.Addr) Fingerprint {
	// ref: 071ff646c9e9
	fp := Fingerprint{Network: NetworkPrefix(addr)}
	fp.Family, fp.Major = uaFamily(userAgent)
	return fp
}

// NetworkPrefix is the masked prefix of addr, or "unknown" for an invalid address.
func NetworkPrefix(addr netip.Addr) string {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return "unknown"
	}
	bits := 48
	if addr.Is4() {
		bits = 24
	}
	p, err := addr.Prefix(bits)
	if err != nil {
		return "unknown"
	}
	return p.String()
}

func uaFamily(ua string) (family, major string) {
	lower := strings.ToLower(ua)
	for _, r := range bindingUAOrder {
		if i := strings.Index(lower, r.token); i >= 0 {
			return r.family, leadingDigits(lower[i+len(r.token):])
		}
	}
	if i := strings.Index(lower, "safari/"); i >= 0 {
		if v := strings.Index(lower, "version/"); v >= 0 {
			return "safari", leadingDigits(lower[v+len("version/"):])
		}
		return "safari", ""
	}
	tok := lower
	if i := strings.IndexAny(tok, "/ ("); i >= 0 {
		tok = tok[:i]
	}
	if tok == "" {
		return "unknown", ""
	}
	if len(tok) > 24 {
		tok = tok[:24]
	}
	return tok, ""
}

func leadingDigits(s string) string {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return s[:n]
}

// Compare reports why now differs from the bound fingerprint. A major or
// minor version change is ignored, since browsers update during a session.
func (f Fingerprint) Compare(now Fingerprint) string {
	// A legacy session stored no address or agent, so that half was never bound.
	net := f.Network != "unknown" && f.Network != now.Network
	ua := f.Family != "unknown" && f.Family != now.Family
	switch {
	case net && ua:
		return BindingBothChanged
	case net:
		return BindingNetworkChanged
	case ua:
		return BindingBrowserChanged
	}
	return BindingSame
}

// Label is the coarse, display-safe form, for example "chrome 126".
func (f Fingerprint) Label() string {
	if f.Major == "" {
		return f.Family
	}
	return f.Family + " " + f.Major
}
