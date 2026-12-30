package apiclient

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

// localDashboardHost is the one name desktop mode serves; a test pins it to the server's constant.
const localDashboardHost = "levelrail.localhost"

// pinnedDialIP is dialed for the local names: the managed VM always forwards it, so [::1] is never needed.
const pinnedDialIP = "127.0.0.1"

// asciiLower refuses non-ASCII, so a Unicode look-alike never folds into the local name.
func asciiLower(s string) string {
	// ref: 31fcad158cf2
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return ""
		}
	}
	return strings.ToLower(s)
}

func isLocalDashboardHost(host string) bool { return asciiLower(host) == localDashboardHost }

// isPinnedHost covers subdomains too, so a redirect below the local name is never resolved either.
func isPinnedHost(host string) bool {
	h := asciiLower(host)
	return h == localDashboardHost || strings.HasSuffix(h, "."+localDashboardHost)
}

func isLocalDashboardURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && isLocalDashboardHost(u.Hostname())
}

// CheckPinnedCleartext is the cleartext check for a request sent through GuardLocalLogin.
func CheckPinnedCleartext(rawURL string, lookupEnv func(string) (string, bool)) error {
	return checkClientCleartext(rawURL, lookupEnv)
}

// checkClientCleartext is CheckCleartextHTTP for requests that go through LocalPinTransport.
func checkClientCleartext(rawURL string, lookupEnv func(string) (string, bool)) error {
	if isLocalDashboardURL(rawURL) {
		return nil
	}
	return CheckCleartextHTTP(rawURL, false, lookupEnv)
}

func newPinnedTransport(base http.RoundTripper) *http.Transport {
	return newCheckedTransport(base, checkLocalForward)
}

// newCheckedTransport dials IPv4 loopback only, and only while check accepts the port.
func newCheckedTransport(base http.RoundTripper, check func(context.Context, string) error) *http.Transport {
	t := &http.Transport{}
	if bt, ok := base.(*http.Transport); ok {
		t = bt.Clone()
	}
	dial := t.DialContext
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	// A proxy would receive the request and its credentials, and would resolve the name itself.
	t.Proxy = nil
	t.DialTLSContext = nil
	// Every request dials, so every request is preceded by a fresh ownership check.
	t.DisableKeepAlives = true
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if err := check(ctx, port); err != nil {
			return nil, err
		}
		conn, err := dial(ctx, network, net.JoinHostPort(pinnedDialIP, port))
		if err != nil {
			return nil, err
		}
		// Checked again on the open connection, before anything is written to it.
		if err := check(ctx, port); err != nil {
			_ = conn.Close()
			return nil, err
		}
		return conn, nil
	}
	return t
}

var pinnedTransport = sync.OnceValue(func() *http.Transport { return newPinnedTransport(http.DefaultTransport) })

type localPinRoute struct{ base http.RoundTripper }

func (r localPinRoute) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := misdirectedLocalToken(req); err != nil {
		return nil, err
	}
	if b, ok := tokenBinding(req); ok && b.ssh {
		return newCheckedTransport(http.DefaultTransport, func(ctx context.Context, port string) error {
			return CheckSSHForward(ctx, port, 0)
		}).RoundTrip(req)
	}
	if dir, ok := devDataDirFor(req); ok {
		return newDevTransport(dir).RoundTrip(req)
	}
	if isPinnedHost(req.URL.Hostname()) {
		return pinnedTransport().RoundTrip(req)
	}
	if p, ok := tlsPinFor(req.URL); ok {
		return p.roundTrip(req)
	}
	if r.base != nil {
		return r.base.RoundTrip(req)
	}
	return http.DefaultTransport.RoundTrip(req)
}

// LocalPinTransport is http.DefaultTransport, except that the local dashboard name is dialed
// only on loopback, only while the VM forward holds the port, and is never resolved or proxied.
func LocalPinTransport() http.RoundTripper { return localPinRoute{} }

// GuardLocalLogin is LocalPinTransport over a caller's own transport for every other address.
func GuardLocalLogin(base http.RoundTripper) http.RoundTripper { return localPinRoute{base: base} }

// tunnelDialOptions sends a websocket dial through the client's own transport, so it gets the
// same loopback pin and server identity check as every other request.
func (c *Client) tunnelDialOptions(header http.Header) *websocket.DialOptions {
	return &websocket.DialOptions{HTTPHeader: header, HTTPClient: &http.Client{Transport: c.hc.Transport}}
}
