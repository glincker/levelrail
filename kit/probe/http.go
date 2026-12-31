package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// maxDrainBytes bounds how much of a response body is read so the
// connection can be reused.
const maxDrainBytes = 64 * 1024

// MaxBodyMatchBytes bounds how much of a body Config.BodyContains searches.
const MaxBodyMatchBytes = 64 * 1024

var (
	errTooManyRedirects = errors.New("too many redirects")
	errNotLoopback      = errors.New("refused: only loopback addresses are allowed")
)

// loopbackControl is a net.Dialer Control hook: it sees the resolved remote IP.
func loopbackControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errNotLoopback
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return errNotLoopback
	}
	return nil
}

// offTargetRedirect stops a redirect that leaves the probed host and port.
type offTargetRedirect struct{ to string }

func (e *offTargetRedirect) Error() string { return "redirect to " + e.to + " refused" }

// sameTarget reports whether next is the probed host and port, without an https to http downgrade.
func sameTarget(probed, next *url.URL) bool {
	if next.Scheme != SchemeHTTPS && next.Scheme != probed.Scheme {
		return false
	}
	return strings.EqualFold(probed.Hostname(), next.Hostname()) && effectivePort(probed) == effectivePort(next)
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == SchemeHTTPS {
		return "443"
	}
	return "80"
}

func loopbackDialer() *net.Dialer { return &net.Dialer{Control: loopbackControl} }

// loopbackClient never uses a proxy and dials loopback addresses only.
func loopbackClient() *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: loopbackDialer().DialContext, DisableKeepAlives: true}}
}

func (p *Prober) httpAttempt(ctx context.Context, addr string, cfg Config, timeout time.Duration) (err error) {
	start := time.Now()
	var statusCode int
	defer func() { p.report(start, addr, statusCode, 0, err) }()

	scheme := cfg.Scheme
	if scheme == "" {
		scheme = SchemeHTTP
	}
	target := scheme + "://" + addr + cfg.Path
	desc := "GET " + target

	want, err := ParseStatusSet(cfg.ExpectedStatus)
	if err != nil {
		return &Failure{Kind: FailureStatus, Reason: desc + ": " + err.Error(), Err: err}
	}

	attemptCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, target, nil)
	if err != nil {
		return &Failure{Kind: FailureConnect, Reason: fmt.Sprintf("%s: build request: %v", desc, err), Err: err}
	}
	for name, value := range cfg.Headers {
		req.Header.Set(name, value)
	}
	if cfg.Host != "" {
		req.Host = cfg.Host
	}

	client := p.clientFor(cfg)
	resp, err := client.Do(req)
	if err != nil {
		timedOut := errors.Is(attemptCtx.Err(), context.DeadlineExceeded)
		return p.transportFailure(desc, cfg, timeout, timedOut, err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes))
		_ = resp.Body.Close()
	}()
	statusCode = resp.StatusCode

	if want.Contains(resp.StatusCode) {
		return matchBody(desc, resp, cfg.BodyContains)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 && !cfg.followRedirects() {
		loc := resp.Header.Get("Location")
		return &Failure{
			Kind:   FailureRedirect,
			Reason: fmt.Sprintf("%s returned %d to %s; set follow_redirects or expected_status (currently %s)", desc, resp.StatusCode, loc, want),
		}
	}
	return &Failure{
		Kind:   FailureStatus,
		Reason: fmt.Sprintf("%s returned %d, expected %s", desc, resp.StatusCode, want),
	}
}

func matchBody(desc string, resp *http.Response, text string) error {
	if text == "" {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBodyMatchBytes))
	if err != nil {
		return &Failure{Kind: FailureStatus, Reason: fmt.Sprintf("%s returned %d but the body could not be read: %v", desc, resp.StatusCode, err), Err: err}
	}
	if !strings.Contains(string(body), text) {
		return &Failure{Kind: FailureStatus, Reason: fmt.Sprintf("%s returned %d but the first %d bytes of the body do not contain %q", desc, resp.StatusCode, MaxBodyMatchBytes, text)}
	}
	return nil
}

func (p *Prober) transportFailure(desc string, cfg Config, timeout time.Duration, timedOut bool, err error) error {
	var verifyErr *tls.CertificateVerificationError
	var offTarget *offTargetRedirect
	switch {
	case errors.As(err, &offTarget):
		return &Failure{Kind: FailureRedirect, Reason: fmt.Sprintf("%s: %v: probes follow redirects only on the probed host and port, not to the app's public domain; point the health path at a page that answers directly, or set follow_redirects: false and accept the 3xx in expected_status", desc, offTarget), Err: err}
	case errors.Is(err, errTooManyRedirects):
		return &Failure{Kind: FailureTooManyHops, Reason: fmt.Sprintf("%s followed more than %d redirects; raise %s or fix the redirect loop", desc, p.limits.MaxRedirects, EnvMaxRedirects), Err: err}
	case errors.As(err, &verifyErr):
		hint := "; set tls_skip_verify for a self-signed certificate"
		if cfg.TLSSkipVerify {
			hint = ""
		}
		return &Failure{Kind: FailureTLS, Reason: fmt.Sprintf("%s: TLS verification failed: %v%s", desc, verifyErr.Err, hint), Err: err}
	case timedOut:
		return &Failure{Kind: FailureTimeout, Reason: fmt.Sprintf("%s timed out after %s", desc, timeout), Err: err}
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return &Failure{Kind: FailureConnect, Reason: fmt.Sprintf("%s: %v", desc, opErr.Err), Err: err}
	}
	return &Failure{Kind: FailureConnect, Reason: fmt.Sprintf("%s: %v", desc, err), Err: err}
}

// clientFor returns a per-attempt shallow copy of p.client with redirect
// and TLS behavior set from cfg; p.client itself is never mutated.
func (p *Prober) clientFor(cfg Config) *http.Client {
	c := *p.client
	maxHops := p.limits.MaxRedirects
	follow := cfg.followRedirects()
	loopbackOnly := p.loopbackOnly
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !follow {
			return http.ErrUseLastResponse
		}
		if loopbackOnly {
			if ip := net.ParseIP(req.URL.Hostname()); ip == nil || !ip.IsLoopback() {
				return errNotLoopback
			}
		}
		if !sameTarget(via[0].URL, req.URL) {
			return &offTargetRedirect{to: req.URL.Scheme + "://" + req.URL.Host}
		}
		if len(via) > maxHops {
			return errTooManyRedirects
		}
		return nil
	}

	if cfg.Scheme != SchemeHTTPS || (!cfg.TLSSkipVerify && cfg.Host == "") {
		return &c
	}
	base, ok := c.Transport.(*http.Transport)
	// A trust store wrapper hands over its current transport, so the overrides below still apply.
	if u, isWrapped := c.Transport.(interface{ Current() *http.Transport }); isWrapped {
		base, ok = u.Current(), true
	}
	if c.Transport == nil {
		base, ok = http.DefaultTransport.(*http.Transport)
	}
	if !ok {
		return &c
	}
	t := base.Clone()
	// A throwaway transport per attempt must not pool idle connections.
	t.DisableKeepAlives = true
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if base.TLSClientConfig != nil {
		tlsCfg = base.TLSClientConfig.Clone()
	}
	if cfg.Host != "" {
		host, _, err := net.SplitHostPort(cfg.Host)
		if err != nil {
			host = cfg.Host
		}
		tlsCfg.ServerName = host
	}
	if cfg.TLSSkipVerify {
		// Opt-in per probe: in-container certificates are usually self-signed.
		tlsCfg.InsecureSkipVerify = true //nolint:gosec // explicit tls_skip_verify on this probe
	}
	t.TLSClientConfig = tlsCfg
	c.Transport = t
	return &c
}
