package proxyroutes

import (
	"bytes"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ProbeTarget is one end to end check: a TLS handshake to Address with SNI
// Domain, then GET Path with the Host header.
type ProbeTarget struct {
	Domain  string
	Address string
	Path    string
	Timeout time.Duration
	// Roots overrides the system roots, for tests.
	Roots *x509.CertPool
	// Marker, when set, is sent so only the built-in ingress can answer it.
	Marker *Marker
}

// Marker is a request header only this server's ingress replies to, with a
// reply value the app behind it cannot know.
type Marker struct {
	Header      string
	Value       string
	ReplyHeader string
	Reply       string
}

// ProbeResult is the outcome of Probe.
type ProbeResult struct {
	Reachable    bool
	StatusCode   int
	CertIssuer   string
	CertNotAfter time.Time
	CertTrusted  bool
	// CertClass says what kind of certificate was presented (see ClassifyCert).
	CertClass string
	// NoRoute is true when the proxy answered with its own "no router matched" 404.
	NoRoute bool
	// Location is the redirect target of a 3xx answer.
	Location string
	// Delivered is true when the Marker reply came back: the proxy handed
	// the request to the built-in ingress.
	Delivered bool
	Err       string
	// Cause is the transport error when no response came back.
	Cause error
}

// WaitingForRoute is the pending message recorded when the proxy had not
// loaded a written route file within the verify window.
const WaitingForRoute = "waiting for the proxy to load the route"

// traefikNotFound is the body Traefik answers with when no router matched.
const traefikNotFound = "404 page not found"

// Probe dials Address (never what DNS says) so a rebinding answer cannot
// point the probe elsewhere, and records the certificate even when it is not
// trusted yet, which is the normal state while ACME is still issuing.
func Probe(ctx context.Context, t ProbeTarget) ProbeResult {
	var res ProbeResult
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: t.Domain,
		// Verified by hand below so an untrusted certificate is reported, not fatal.
		InsecureSkipVerify: true, //nolint:gosec // VerifyConnection does the verification and records the outcome
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("no certificate presented")
			}
			leaf := cs.PeerCertificates[0]
			res.CertIssuer = issuerName(leaf)
			res.CertNotAfter = leaf.NotAfter
			inter := x509.NewCertPool()
			for _, c := range cs.PeerCertificates[1:] {
				inter.AddCert(c)
			}
			_, err := leaf.Verify(x509.VerifyOptions{DNSName: t.Domain, Intermediates: inter, Roots: t.Roots})
			res.CertTrusted = err == nil
			res.CertClass = ClassifyCert(leaf.Issuer.CommonName, firstOrg(leaf.Issuer.Organization), leaf.Subject.CommonName,
				bytes.Equal(leaf.RawIssuer, leaf.RawSubject), res.CertTrusted)
			return nil
		},
	}
	dialer := &net.Dialer{}
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: tlsCfg,
			// One transport per probe: nothing would ever reuse the connection.
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, network, t.Address)
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	u := url.URL{Scheme: "https", Host: t.Domain, Path: t.Path}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		res.Err = "invalid domain"
		return res
	}
	if t.Marker != nil {
		req.Header.Set(t.Marker.Header, t.Marker.Value)
	}
	resp, err := client.Do(req) //nolint:gosec // dialed address is fixed above, the URL only carries SNI and Host
	if err != nil {
		res.Cause = err
		res.Err = "could not reach https://" + t.Domain + " through " + t.Address + ": " + err.Error()
		return res
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	res.StatusCode = resp.StatusCode
	res.Location = resp.Header.Get("Location")
	if t.Marker != nil && t.Marker.Reply != "" {
		got := resp.Header.Get(t.Marker.ReplyHeader)
		res.Delivered = subtle.ConstantTimeCompare([]byte(got), []byte(t.Marker.Reply)) == 1
	}
	switch {
	case resp.StatusCode == http.StatusNotFound && strings.TrimSpace(string(body)) == traefikNotFound:
		res.NoRoute = true
		res.Err = "the proxy has no route for this domain yet (it answered with its own 404)"
	case resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusGatewayTimeout:
		res.Err = fmt.Sprintf("the proxy could not reach this server (status %d): check the upstream host and that the listener accepts connections from the proxy", resp.StatusCode)
	case resp.StatusCode >= http.StatusInternalServerError:
		res.Err = fmt.Sprintf("the route answered with status %d", resp.StatusCode)
	default:
		res.Reachable = true
	}
	if res.Reachable && !res.CertTrusted {
		res.Err = UntrustedMessage(res.CertClass, res.CertIssuer)
	}
	return res
}

func firstOrg(o []string) string {
	if len(o) > 0 {
		return o[0]
	}
	return ""
}

func issuerName(c *x509.Certificate) string {
	if c.Issuer.CommonName != "" {
		return c.Issuer.CommonName
	}
	if len(c.Issuer.Organization) > 0 {
		return c.Issuer.Organization[0]
	}
	return "unknown"
}

// RouterLoaded asks Traefik's API at base (http://127.0.0.1:8080) whether
// router is loaded and enabled. Only used when the API is insecure and local.
func RouterLoaded(ctx context.Context, base, router string, timeout time.Duration) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/api/http/routers/"+url.PathEscape(router), nil)
	if err != nil {
		return false, err
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req) //nolint:gosec // base is a fixed loopback address
	if err != nil {
		return false, fmt.Errorf("traefik api: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("traefik api answered %d", resp.StatusCode)
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return false, fmt.Errorf("traefik api: %w", err)
	}
	return body.Status == "enabled", nil
}
