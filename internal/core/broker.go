package core

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// BrokerRoute is what a credential broker route asks for, before it is stored.
type BrokerRoute struct {
	Upstream string
	Header   string
}

// ErrBrokerRefused wraps the reason a route was refused.
var ErrBrokerRefused = errors.New("credential broker route refused")

// blockedBrokerHeaders cannot carry an injected credential, they would change how a request is routed or framed.
var blockedBrokerHeaders = map[string]bool{
	"host": true, "content-length": true, "transfer-encoding": true, "connection": true,
	"upgrade": true, "te": true, "trailer": true, "proxy-authorization": true, "proxy-authenticate": true,
}

// DecideBrokerRoute is the basic built-in rule for which upstream hosts and headers may receive a
// brokered credential: https only, a public looking hostname, no embedded credentials, a plain token header.
func DecideBrokerRoute(r BrokerRoute) (host string, err error) {
	// ref: a9e581bc44be
	u, perr := url.Parse(strings.TrimSpace(r.Upstream))
	switch {
	case perr != nil || u.Scheme != "https" || u.Hostname() == "":
		return "", refuse("upstream must be an https URL with a host")
	case u.User != nil || u.RawQuery != "" || u.Fragment != "":
		return "", refuse("upstream must not carry credentials, a query or a fragment")
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") || !strings.Contains(h, ".") {
		return "", refuse("upstream host must be a public hostname")
	}
	if ip, perr := netip.ParseAddr(h); perr == nil {
		if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
			return "", refuse("upstream host must be a public address")
		}
	}
	if r.Header == "" || !httpguts.ValidHeaderFieldName(r.Header) {
		return "", refuse("header must be a valid HTTP header name")
	}
	if blockedBrokerHeaders[strings.ToLower(r.Header)] {
		return "", refuse("header cannot carry a credential")
	}
	return h, nil
}

func refuse(msg string) error { return fmt.Errorf("%w: %s", ErrBrokerRefused, msg) }
