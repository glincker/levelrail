package tracking

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// maxResponseBytes bounds what a server can make us read.
const maxResponseBytes = 4 << 20

// ClientOptions carries the egress guard and the time limit of one call.
type ClientOptions struct {
	Guard   trafficpolicy.EgressGuard
	Timeout time.Duration
}

type client struct {
	http *http.Client
	// plain serves http URLs and reaches internal addresses only.
	plain *http.Client
	base  string
	key   string
}

// statusError is a refusal without the response body, which could echo what we sent.
type statusError struct{ code int }

func (e *statusError) Error() string { return fmt.Sprintf("the server answered %d", e.code) }

func (e *statusError) Is(target error) bool {
	// ref: cbef8ddfb93a
	switch e.code {
	case http.StatusUnauthorized, http.StatusForbidden:
		return target == ErrUnauthorized
	case http.StatusNotFound:
		return target == ErrNotFound
	case http.StatusTooManyRequests:
		return target == ErrUnavailable
	}
	return e.code >= http.StatusInternalServerError && target == ErrUnavailable
}

// unreachableError is a transport failure told in words that are safe to show.
type unreachableError struct{ text string }

func (e *unreachableError) Error() string { return e.text }

func (e *unreachableError) Is(target error) bool { return target == ErrUnavailable }

func newClient(base, key string, opts ClientOptions) *client {
	return &client{base: base, key: key, http: newHTTPClient(opts, false), plain: newHTTPClient(opts, true)}
}

// newHTTPClient checks the address at dial time, so DNS that changes later cannot reach a refused host.
// Redirects are not followed: the key goes only to the address the operator saved.
func newHTTPClient(opts ClientOptions, plain bool) *http.Client {
	dialer := &net.Dialer{Timeout: opts.Timeout, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if err := opts.Guard.Check(ap.Addr()); err != nil {
			return err
		}
		// The strict guard refuses exactly the internal addresses, so passing it means the internet.
		if plain && (trafficpolicy.EgressGuard{}).Check(ap.Addr()) == nil {
			return ErrPlainHTTP
		}
		return nil
	}}
	return &http.Client{
		Timeout:       opts.Timeout,
		Transport:     &http.Transport{Proxy: nil, DialContext: dialer.DialContext, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// call sends one JSON request with the key and decodes the answer into out when it is not nil.
func (c *client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("tracking: encode request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return ErrBaseURL
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.do(req, out)
}

func (c *client) do(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	hc := c.http
	if req.URL.Scheme == "http" {
		hc = c.plain
	}
	res, err := hc.Do(req)
	if err != nil {
		if errors.Is(err, trafficpolicy.ErrBlockedTarget) {
			return trafficpolicy.ErrBlockedTarget
		}
		if errors.Is(err, ErrPlainHTTP) {
			return ErrPlainHTTP
		}
		// The transport error names the full URL; the host is enough.
		var ue *url.Error
		if errors.As(err, &ue) && ue.Timeout() {
			return &unreachableError{req.URL.Hostname() + " did not answer in time"}
		}
		return &unreachableError{"could not reach " + req.URL.Hostname()}
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return &statusError{code: res.StatusCode}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxResponseBytes)).Decode(out); err != nil {
		return fmt.Errorf("%s did not answer with the expected JSON", req.URL.Hostname())
	}
	return nil
}
