package domainconnect

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Errors returned by the guarded fetcher.
var (
	ErrBlockedAddress = errors.New("domainconnect: address is not allowed")
	ErrTooLarge       = errors.New("domainconnect: response is too large")
	ErrRedirect       = errors.New("domainconnect: redirects are not followed")
	ErrBadURL         = errors.New("domainconnect: url must be https with a host name")
)

// Ranges that net/netip does not classify as private but that must never be dialed.
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("fec0::/10"),
}

// addrAllowed reports whether a public-internet address may be dialed.
func addrAllowed(a netip.Addr, allowLoopback bool) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalUnicast() || a.IsInterfaceLocalMulticast() {
		return false
	}
	if a.IsLoopback() {
		return allowLoopback
	}
	if a.IsPrivate() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

type lookupFunc func(ctx context.Context, host string) ([]netip.Addr, error)

func systemLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// Fetcher does GET requests that can only reach public addresses.
type Fetcher struct {
	timeout  time.Duration
	maxBytes int64
	lookup   lookupFunc
	// Tests only: allow loopback and trust the test server certificate.
	allowLoopback bool
	tlsConfig     *tls.Config
}

// NewFetcher needs both limits from settings; there are no built-in defaults.
func NewFetcher(timeout time.Duration, maxBytes int64) (*Fetcher, error) {
	if timeout <= 0 || maxBytes <= 0 {
		return nil, fmt.Errorf("%w: timeout and size cap are required", ErrBadInput)
	}
	return &Fetcher{timeout: timeout, maxBytes: maxBytes, lookup: systemLookup}, nil
}

// resolvePublic resolves host and fails unless every answer is allowed.
func (f *Fetcher) resolvePublic(ctx context.Context, host string) ([]netip.Addr, error) {
	if _, err := netip.ParseAddr(host); err == nil {
		return nil, fmt.Errorf("%w: IP literal %s", ErrBadURL, host)
	}
	addrs, err := f.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("domainconnect: %s did not resolve", host)
	}
	for _, a := range addrs {
		if !addrAllowed(a, f.allowLoopback) {
			return nil, fmt.Errorf("%w: %s resolves to %s", ErrBlockedAddress, host, a.Unmap())
		}
	}
	return addrs, nil
}

// checkURL validates the shape of a URL we are about to fetch.
func checkURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, ErrBadURL
	}
	return u, nil
}

// Get returns the body and status of an https URL. The name is resolved once
// before the request and again at dial time, and the dial goes to the checked
// address, so a name that flips to a private address between the two is refused.
func (f *Fetcher) Get(ctx context.Context, raw string) ([]byte, int, error) {
	u, err := checkURL(raw)
	if err != nil {
		return nil, 0, err
	}
	if _, err := f.resolvePublic(ctx, strings.ToLower(u.Hostname())); err != nil {
		return nil, 0, err
	}
	dialer := &net.Dialer{Timeout: f.timeout}
	tr := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		TLSClientConfig:   f.tlsConfig,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			addrs, err := f.resolvePublic(ctx, host)
			if err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(addrs[0].Unmap().String(), port))
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Transport: tr,
		Timeout:   f.timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrRedirect
		},
	}
	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrRedirect) {
			return nil, 0, ErrRedirect
		}
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes+1))
	// Closing on timeout can make the server end the stream cleanly before our socket shuts, so EOF alone is not complete.
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if int64(len(body)) > f.maxBytes {
		return nil, resp.StatusCode, ErrTooLarge
	}
	return body, resp.StatusCode, nil
}
