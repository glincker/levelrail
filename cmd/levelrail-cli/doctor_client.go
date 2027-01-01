package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/clistyle"
	"github.com/glincker/levelrail/internal/cliupdate"
	"github.com/glincker/levelrail/internal/macosrt"
)

// Thresholds and timeouts for the client-side checks, all overridable from the environment.
const (
	envDoctorDNSTimeout    = "APP_DOCTOR_DNS_TIMEOUT"
	envDoctorTLSTimeout    = "APP_DOCTOR_TLS_TIMEOUT"
	envDoctorAPITimeout    = "APP_DOCTOR_API_TIMEOUT"
	envDoctorSlowLatency   = "APP_DOCTOR_SLOW_LATENCY"
	envDoctorClockSkew     = "APP_DOCTOR_CLOCK_SKEW"
	envDoctorCertExpiry    = "APP_DOCTOR_CERT_EXPIRY_WARN"
	envDoctorClientChecks  = "APP_DOCTOR_CLIENT_CHECKS"
	defaultDoctorDNSWait   = 5 * time.Second
	defaultDoctorTLSWait   = 8 * time.Second
	defaultDoctorAPIWait   = 10 * time.Second
	defaultDoctorSlow      = 2 * time.Second
	defaultDoctorClockSkew = 60 * time.Second
	defaultDoctorCertWarn  = 7 * 24 * time.Hour
	doctorBodyLimit        = 1 << 16
	updatesPath            = "/api/v1/updates"
)

type doctorStatus string

const (
	doctorOK      doctorStatus = "ok"
	doctorWarn    doctorStatus = "warn"
	doctorFail    doctorStatus = "fail"
	doctorSkipped doctorStatus = "skipped"
)

// doctorClientCheck is one line of the "This machine" section. Message is the one-line result,
// Detail is optional muted context, Why and Next are set for warn and fail.
type doctorClientCheck struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Status  doctorStatus `json:"status"`
	Message string       `json:"message"`
	Detail  string       `json:"detail,omitempty"`
	Why     string       `json:"why,omitempty"`
	Next    []string     `json:"next,omitempty"`
}

type doctorClientReport struct {
	OK      bool                `json:"ok"`
	Profile string              `json:"profile"`
	Server  string              `json:"server_url"`
	Checks  []doctorClientCheck `json:"checks"`
}

// doctorClientInput carries the resolved target. The token is used for one request and never reported.
type doctorClientInput struct {
	Prog, Profile, APIURL, Token string
	Creds                        credentials
}

// doctorClientDeps are the seams tests replace: clock, resolver, TLS roots and cache write.
type doctorClientDeps struct {
	LookupEnv     func(string) (string, bool)
	Now           func() time.Time
	LookupIPAddr  func(ctx context.Context, host string) ([]net.IPAddr, error)
	TLSConfig     *tls.Config
	RecordVersion func(serverURL, ver string)
	// CachedServerVersion is the version an earlier command recorded for this server, or empty.
	CachedServerVersion func(serverURL string) string
	CLIVersion          string
	// SystemProxy returns "scutil --proxy" output on macOS; nil skips the comparison.
	SystemProxy func() (string, error)
}

type doctorClientRun struct {
	in         doctorClientInput
	d          doctorClientDeps
	u          *url.URL
	host, port string
	proxy      *url.URL
	proxyVar   string
	pinBad     bool
	dnsFailed  bool
	reachable  bool
	serverVer  string
	serverDate time.Time
}

// runDoctorClientChecks runs the checks in a fixed order; a failed step skips only what depends on it.
func runDoctorClientChecks(ctx context.Context, in doctorClientInput, d doctorClientDeps) doctorClientReport {
	// tag: 2630a05394c0
	rep := doctorClientReport{Profile: in.Profile, Server: in.APIURL}
	r := &doctorClientRun{in: in, d: d}
	prof := r.checkProfile()
	rep.Checks = append(rep.Checks, prof)
	if r.u == nil {
		rep.OK = false
		return rep
	}
	r.proxy, r.proxyVar = doctorProxyFor(d.LookupEnv, r.u.Scheme, r.host, r.port)
	dns := r.checkDNS(ctx)
	r.dnsFailed = dns.Status == doctorFail
	rep.Checks = append(rep.Checks, dns, r.checkTLS(ctx))
	api := r.checkAPI(ctx)
	rep.Checks = append(rep.Checks, api, r.checkProxy(), r.checkSkew(), r.checkClock())
	rep.OK = true
	for _, c := range rep.Checks {
		if c.Status == doctorFail {
			rep.OK = false
		}
	}
	return rep
}

func (r *doctorClientRun) wait(env string, def time.Duration) time.Duration {
	return durationEnv(r.d.LookupEnv, env, def)
}

func (r *doctorClientRun) checkProfile() doctorClientCheck {
	c := doctorClientCheck{ID: "profile", Name: "Profile"}
	u, err := url.Parse(r.in.APIURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		c.Status, c.Message = doctorFail, fmt.Sprintf("profile %q has no usable server URL (%q)", r.in.Profile, apiclient.ShownURL(r.in.APIURL))
		c.Why = "the server URL must look like https://host"
		c.Next = []string{loginFix(r.in.Prog, r.in.Profile, "https://<your-server>")}
		return c
	}
	r.u, r.host, r.port = u, u.Hostname(), u.Port()
	if r.port == "" {
		r.port = map[string]string{"https": "443", "http": "80"}[u.Scheme]
	}
	c.Message = fmt.Sprintf("profile %q, %s", r.in.Profile, apiclient.ShownURL(strings.TrimRight(r.in.APIURL, "/")))
	if r.in.Token == "" {
		c.Status, c.Why = doctorWarn, "no saved login or token for this profile"
		c.Next = []string{loginFix(r.in.Prog, r.in.Profile, apiclient.ShownURL(r.in.APIURL))}
		c.Message += ", not signed in"
		return c
	}
	c.Status, c.Message = doctorOK, c.Message+", signed in"
	if exp, ok := parseExpiry(r.in.Creds.TokenExpiresAt); ok && r.in.Creds.Token == r.in.Token {
		left := exp.Sub(r.d.Now())
		switch {
		case left <= 0:
			c.Status, c.Why = doctorFail, "the saved token has expired"
			c.Next = []string{loginFix(r.in.Prog, r.in.Profile, r.in.APIURL)}
			c.Message += ", token expired"
		// The managed VM's token is short lived by design and vm login renews it.
		case r.in.Profile != apiclient.LocalProfile && left < r.wait(envExpiryWarnWindow, defaultExpiryWarnWindow):
			c.Status, c.Why = doctorWarn, "the saved token expires soon"
			c.Next = []string{loginFix(r.in.Prog, r.in.Profile, r.in.APIURL)}
			c.Message += ", token expires in " + humanLeft(left)
		default:
			c.Message += ", token expires in " + humanLeft(left)
		}
	}
	return c
}

func privateAddr(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

func (r *doctorClientRun) checkDNS(ctx context.Context) doctorClientCheck {
	c := doctorClientCheck{ID: "dns", Name: "DNS"}
	if net.ParseIP(r.host) != nil {
		c.Status, c.Message = doctorSkipped, "the URL has an IP address, nothing to look up"
		return c
	}
	cctx, cancel := context.WithTimeout(ctx, r.wait(envDoctorDNSTimeout, defaultDoctorDNSWait))
	defer cancel()
	addrs, err := r.d.LookupIPAddr(cctx, r.host)
	if err != nil {
		c.Status = doctorFail
		var de *net.DNSError
		switch {
		case errors.As(err, &de) && de.IsNotFound:
			c.Message, c.Why = fmt.Sprintf("no such host: %s", r.host), "the name does not exist in DNS, check the spelling or the server URL"
		case errors.As(err, &de) && de.IsTimeout, errors.Is(err, context.DeadlineExceeded):
			c.Message, c.Why = fmt.Sprintf("lookup of %s timed out", r.host), "the DNS server did not answer, check this machine's network or DNS settings"
		default:
			c.Message, c.Why = fmt.Sprintf("lookup of %s failed", r.host), innermost(err)
		}
		c.Next = []string{loginFix(r.in.Prog, r.in.Profile, "https://<your-server>")}
		return c
	}
	var v4, v6 []string
	private := false
	for _, a := range addrs {
		if a.IP.To4() != nil {
			v4 = append(v4, a.IP.String())
		} else {
			v6 = append(v6, a.IP.String())
		}
		private = private || privateAddr(a.IP)
	}
	sort.Strings(v4)
	sort.Strings(v6)
	c.Status = doctorOK
	c.Message = fmt.Sprintf("%s resolves to %d address(es)", r.host, len(addrs))
	c.Detail = strings.Join(append(v4, v6...), ", ")
	if private {
		c.Status, c.Why = doctorWarn, "the name resolves to a private address, it only works on that network or over its VPN"
		c.Next = []string{"connect to the VPN or network the server is on, or use its public name"}
	}
	return c
}

// tlsFailure explains a certificate or protocol failure in one line, or reports false for other errors.
func tlsFailure(err error) (string, bool) {
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var hdr tls.RecordHeaderError
	switch {
	case errors.As(err, &unknown):
		return "the certificate is not trusted (self-signed or unknown issuer)", true
	case errors.As(err, &host):
		return "the certificate is not valid for this host name", true
	case errors.As(err, &invalid):
		return "the certificate is expired or not valid yet", true
	case errors.As(err, &hdr):
		return "the server did not answer with TLS, check http versus https in the URL", true
	}
	return "", false
}

// netFailure explains a connection failure in one line.
func netFailure(err error) string {
	var de *net.DNSError
	var ne net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "no answer before the timeout, the server may be down or blocked on this network"
	case errors.As(err, &de):
		return "the host name did not resolve"
	case strings.Contains(err.Error(), "connection refused"):
		return "connection refused, nothing is listening at that address"
	case strings.Contains(err.Error(), "connection reset"):
		return "the connection was reset by the server or a proxy"
	}
	return innermost(err)
}

func (r *doctorClientRun) tlsConfig() *tls.Config {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if r.d.TLSConfig != nil {
		cfg = r.d.TLSConfig.Clone()
	}
	cfg.ServerName = r.host
	return cfg
}

func (r *doctorClientRun) httpClient(timeout time.Duration) *http.Client {
	tr := &http.Transport{
		Proxy: func(*http.Request) (*url.URL, error) { return r.proxy, nil },
		// A fresh transport per run keeps one check's connection from hiding the next one's failure.
		TLSClientConfig:       r.tlsConfig(),
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		DisableKeepAlives:     true,
	}
	return &http.Client{
		Timeout:       timeout,
		Transport:     apiclient.UserAgentTransport(apiclient.GuardLocalLogin(tr), cliUserAgent()),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

const doctorSkipDNS = "skipped because DNS failed"

func (r *doctorClientRun) checkTLS(ctx context.Context) doctorClientCheck {
	c := doctorClientCheck{ID: "tls", Name: "TLS"}
	if r.dnsFailed {
		c.Status, c.Message = doctorSkipped, doctorSkipDNS
		return c
	}
	if r.u.Scheme != "https" {
		c.Status, c.Message = doctorSkipped, "the URL is plain http, there is no certificate to check"
		return c
	}
	if r.proxy != nil {
		c.Status, c.Message = doctorSkipped, "requests go through a proxy, the certificate is checked by the API call below"
		return c
	}
	timeout := r.wait(envDoctorTLSTimeout, defaultDoctorTLSWait)
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: timeout}, Config: r.tlsConfig()}
	conn, err := dialer.DialContext(dctx, "tcp", net.JoinHostPort(r.host, r.port))
	if err != nil {
		c.Status = doctorFail
		if why, ok := tlsFailure(err); ok {
			c.Message, c.Why = "TLS handshake failed", why
			c.Next = []string{"fix the certificate on the server, then run " + r.in.Prog + " doctor"}
		} else {
			c.Message, c.Why = fmt.Sprintf("could not connect to %s:%s", r.host, r.port), netFailure(err)
			c.Next = []string{"check the URL and your firewall, then run " + r.in.Prog + " doctor"}
		}
		return c
	}
	took := time.Since(start)
	state := conn.(*tls.Conn).ConnectionState()
	_ = conn.Close()
	c.Status = doctorOK
	c.Message = fmt.Sprintf("connected and the certificate is valid for %s", r.host)
	c.Detail = fmt.Sprintf("connect %dms", took.Milliseconds())
	if len(state.PeerCertificates) > 0 {
		left := state.PeerCertificates[0].NotAfter.Sub(r.d.Now())
		c.Detail += ", certificate expires in " + humanLeft(left)
		if left < r.wait(envDoctorCertExpiry, defaultDoctorCertWarn) {
			c.Status, c.Why = doctorWarn, "the certificate expires soon, browsers and the CLI will refuse it after that"
			c.Next = []string{"renew the certificate on the server"}
		}
	}
	r.checkPin(ctx, &c)
	return c
}

// checkPin compares the live server identity with the pinned one; it never replaces a pin.
func (r *doctorClientRun) checkPin(ctx context.Context, c *doctorClientCheck) {
	if r.in.Creds.InstanceID == "" {
		c.Detail += ", server not pinned yet"
		return
	}
	info, err := apiclient.FetchInstanceInfo(ctx, r.httpClient(r.wait(envDoctorAPITimeout, defaultDoctorAPIWait)), r.in.APIURL)
	switch {
	case err != nil:
		c.Detail += ", pin not verified"
	case info != nil && info.InstanceID == r.in.Creds.InstanceID && info.Fingerprint == r.in.Creds.Fingerprint:
		c.Detail += ", matches the pinned server " + apiclient.ShortInstanceID(info.InstanceID)
	default:
		r.pinBad = true
		c.Status, c.Message = doctorFail, "this URL answers as a different server than the one pinned"
		c.Why = fmt.Sprintf("profile %q is pinned to %q (%s), fingerprint %s", r.in.Profile, r.in.Creds.ServerName, apiclient.ShortInstanceID(r.in.Creds.InstanceID), r.in.Creds.Fingerprint)
		c.Next = []string{fmt.Sprintf("%s auth login --reauth --profile %s --api-url %s", r.in.Prog, r.in.Profile, r.in.APIURL)}
	}
}

// checkAPI makes one GET. With a token it is /api/v1/updates, the call "version --server" makes;
// without one it is the public identity route, which still proves reachability and gives a Date header.
func (r *doctorClientRun) checkAPI(ctx context.Context) doctorClientCheck {
	c := doctorClientCheck{ID: "api", Name: "Server API"}
	if r.dnsFailed {
		c.Status, c.Message = doctorSkipped, doctorSkipDNS
		return c
	}
	if r.pinBad {
		c.Status, c.Message = doctorSkipped, "not sending the token to a server that does not match its pin"
		return c
	}
	path, token := "/api/v1/instance", ""
	if r.in.Token != "" {
		if err := apiclient.CheckPinnedCleartext(r.in.APIURL, r.d.LookupEnv); err != nil {
			c.Status, c.Message = doctorSkipped, "not sending the token over plain http to a remote host"
			return c
		}
		path, token = updatesPath, r.in.Token
	}
	timeout := r.wait(envDoctorAPITimeout, defaultDoctorAPIWait)
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, strings.TrimRight(r.in.APIURL, "/")+path, nil)
	if err != nil {
		c.Status, c.Message = doctorFail, "could not build the request"
		return c
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	start := time.Now()
	resp, err := r.httpClient(timeout).Do(req) //nolint:gosec // the operator's own server URL
	if err != nil {
		return r.apiTransportFailure(c, err)
	}
	defer func() { _ = resp.Body.Close() }()
	took := time.Since(start)
	r.reachable = true
	r.serverDate, _ = http.ParseTime(resp.Header.Get("Date"))
	c.Detail = fmt.Sprintf("HTTP %d in %dms", resp.StatusCode, took.Milliseconds())
	if resp.StatusCode == http.StatusForbidden {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, doctorBodyLimit))
		if fw := apiclient.FirewallBlockOf(resp, body); fw != nil {
			c.Status, c.Message = doctorFail, "blocked by the instance's ingress firewall (bot list or IP rule)"
			c.Why, c.Next = fw.Explain(r.in.Prog)
			return c
		}
	}
	if token == "" {
		c.Status, c.Message = doctorSkipped, "server reachable, the auth check needs a login"
		c.Why, c.Next = "no saved login or token for this profile", []string{loginFix(r.in.Prog, r.in.Profile, r.in.APIURL)}
		return c
	}
	r.apiStatus(&c, resp, took)
	return c
}

func (r *doctorClientRun) apiTransportFailure(c doctorClientCheck, err error) doctorClientCheck {
	c.Status = doctorFail
	if why, ok := tlsFailure(err); ok {
		c.Message, c.Why = "TLS handshake failed", why
		c.Next = []string{"fix the certificate on the server, then run " + r.in.Prog + " doctor"}
		return c
	}
	c.Message, c.Why = fmt.Sprintf("could not reach %s", apiclient.ShownURL(strings.TrimRight(r.in.APIURL, "/"))), netFailure(err)
	c.Next = []string{"check the URL, the proxy settings and your firewall"}
	return c
}

func (r *doctorClientRun) apiStatus(c *doctorClientCheck, resp *http.Response, took time.Duration) {
	switch code := resp.StatusCode; {
	case code >= 200 && code < 300:
		var out apiclient.UpdatesResource
		_ = json.NewDecoder(io.LimitReader(resp.Body, doctorBodyLimit)).Decode(&out)
		r.serverVer = apiclient.CleanServerVersion(out.CurrentVersion)
		c.Status, c.Message = doctorOK, "authenticated request accepted"
		if took > r.wait(envDoctorSlowLatency, defaultDoctorSlow) {
			c.Status, c.Why = doctorWarn, "the server answered, but slowly"
			c.Next = []string{"check the network path or the server load with " + r.in.Prog + " doctor"}
		}
	case code == http.StatusUnauthorized:
		c.Status, c.Message = doctorFail, "the server rejected the token"
		c.Why, c.Next = "the token is expired, revoked or missing", []string{loginFix(r.in.Prog, r.in.Profile, r.in.APIURL)}
	case code == http.StatusForbidden:
		c.Status, c.Message = doctorWarn, "the token is valid but lacks an ability"
		c.Why, c.Next = "this call needs an ability the token does not have", []string{r.in.Prog + " whoami"}
	case code == http.StatusNotFound:
		c.Status, c.Message = doctorFail, "the server has no such route"
		c.Why, c.Next = "the base URL is wrong (a path or another service) or the server is an old release", []string{"check --api-url, or upgrade the server"}
	case code >= 500:
		c.Status, c.Message = doctorFail, fmt.Sprintf("the server answered with an error (HTTP %d)", code)
		c.Why, c.Next = "the control plane is up but failing, this is not your login", []string{"look at the server's logs, or run " + r.in.Prog + " doctor from the server host"}
	default:
		c.Status, c.Message = doctorWarn, fmt.Sprintf("unexpected answer (HTTP %d)", code)
		c.Why, c.Next = "a proxy or another service may be answering instead of the control plane", []string{"check --api-url"}
	}
}

func (r *doctorClientRun) checkProxy() doctorClientCheck {
	c := doctorClientCheck{ID: "proxy", Name: "Proxy"}
	if r.proxy == nil {
		c.Status, c.Message = doctorOK, "no proxy applies to this server"
		if r.proxyVar != "" {
			c.Message = r.proxyVar
			return c
		}
		r.checkSystemProxy(&c)
		return c
	}
	c.Status = doctorWarn
	c.Message = fmt.Sprintf("requests to this server go through %s://%s", r.proxy.Scheme, r.proxy.Host)
	c.Detail = "from the environment, not dialed by this check"
	c.Why = "a proxy in the way is a common cause of timeouts and certificate errors"
	c.Next = []string{"if the server is on your own network, add its host to NO_PROXY"}
	return c
}

// checkSystemProxy warns when the browser goes through a proxy that this command does not use.
func (r *doctorClientRun) checkSystemProxy(c *doctorClientCheck) {
	if r.d.SystemProxy == nil || isLoopbackName(r.host) {
		return
	}
	out, err := r.d.SystemProxy()
	if err != nil {
		return
	}
	p := macosrt.ParseSystemProxy(out)
	addr, name := p.HTTPS, "HTTPS_PROXY"
	if r.u.Scheme == "http" {
		addr, name = p.HTTP, "HTTP_PROXY"
	}
	switch {
	case p.Bypasses(r.host):
	case addr != "":
		c.Status = doctorWarn
		c.Message = "macOS uses the proxy " + addr + ", this command does not"
		c.Why = "the browser can reach a server that the command line cannot"
		c.Next = []string{"export " + name + "=http://" + addr}
	case p.Script:
		c.Status = doctorWarn
		c.Message = "macOS uses an automatic proxy script, which this command cannot follow"
		c.Why = "the browser can reach a server that the command line cannot"
		c.Next = []string{"ask for the proxy address, then: export " + name + "=http://<host:port>"}
	}
}

func (r *doctorClientRun) checkSkew() doctorClientCheck {
	c := doctorClientCheck{ID: "version", Name: "Version"}
	if r.dnsFailed {
		c.Status, c.Message = doctorSkipped, doctorSkipDNS
		return c
	}
	server := r.serverVer
	if server != "" {
		if r.d.RecordVersion != nil {
			r.d.RecordVersion(r.in.APIURL, server)
		}
	} else if r.d.CachedServerVersion != nil {
		server = r.d.CachedServerVersion(strings.TrimRight(r.in.APIURL, "/"))
	}
	if server == "" {
		c.Status = doctorSkipped
		if r.in.Token == "" {
			c.Message = "sign in to compare"
		} else {
			c.Message = "the server version is only read by a successful authenticated call"
		}
		return c
	}
	c.Message = fmt.Sprintf("this %s is %s, the server is %s", r.in.Prog, r.d.CLIVersion, server)
	v := evaluateSkew(r.d.CLIVersion, server, skewMinorWindow)
	if _, ok := parseSkewVersion(r.d.CLIVersion); !ok {
		c.Status, c.Message = doctorSkipped, "this is a development build, versions are not compared"
		return c
	}
	if v == skewWarn {
		_, why, next := skewMessage(r.in.Prog, r.d.CLIVersion, server, v, r.d.LookupEnv)
		c.Status, c.Why, c.Next = doctorWarn, why, next
		return c
	}
	c.Status = doctorOK
	return c
}

func (r *doctorClientRun) checkClock() doctorClientCheck {
	c := doctorClientCheck{ID: "clock", Name: "Clock"}
	if r.serverDate.IsZero() {
		c.Status, c.Message = doctorSkipped, "the server sent no Date header"
		return c
	}
	diff := r.serverDate.Sub(r.d.Now())
	abs := diff
	if abs < 0 {
		abs = -abs
	}
	dir := "behind"
	if diff < 0 {
		dir = "ahead of"
	}
	c.Detail = "compared with the server's Date header"
	if abs <= r.wait(envDoctorClockSkew, defaultDoctorClockSkew) {
		c.Status, c.Message = doctorOK, "this machine's clock agrees with the server"
		return c
	}
	c.Status = doctorWarn
	c.Message = fmt.Sprintf("this machine's clock is %s %s the server", abs.Round(time.Second), dir)
	c.Why = "clock drift makes tokens and certificates look expired or not yet valid"
	c.Next = []string{"turn on automatic time sync (macOS: System Settings, Date & Time; Linux: timedatectl set-ntp true)"}
	return c
}

// doctorProxyFor mirrors the standard proxy environment lookup for one target without dialing anything.
func doctorProxyFor(lookup func(string) (string, bool), scheme, host, port string) (*url.URL, string) {
	names := []string{"HTTPS_PROXY", "https_proxy"}
	if scheme == "http" {
		names = []string{"HTTP_PROXY", "http_proxy"}
	}
	var raw string
	for _, n := range names {
		if v, ok := lookup(n); ok && strings.TrimSpace(v) != "" {
			raw = strings.TrimSpace(v)
			break
		}
	}
	if raw == "" {
		return nil, ""
	}
	if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return nil, "a proxy is set, but loopback addresses never use it"
	}
	for _, n := range []string{"NO_PROXY", "no_proxy"} {
		if v, ok := lookup(n); ok && noProxyMatch(v, host, port) {
			return nil, "a proxy is set, but NO_PROXY excludes this host"
		}
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, ""
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, ""
}

func noProxyMatch(list, host, port string) bool {
	ip := net.ParseIP(host)
	for _, e := range strings.Split(list, ",") {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if e == "*" {
			return true
		}
		if _, cidr, err := net.ParseCIDR(e); err == nil {
			if ip != nil && cidr.Contains(ip) {
				return true
			}
			continue
		}
		eh, ep := e, ""
		if h, p, err := net.SplitHostPort(e); err == nil {
			eh, ep = h, p
		}
		if ep != "" && ep != port {
			continue
		}
		eh = strings.TrimPrefix(strings.TrimPrefix(eh, "*"), ".")
		lh := strings.ToLower(host)
		if lh == eh || strings.HasSuffix(lh, "."+eh) {
			return true
		}
	}
	return false
}

func clientStatusLabel(s doctorStatus) string {
	if s == doctorSkipped {
		return "skip"
	}
	return string(s)
}

func paintDoctorStatus(st clistyle.Styler, s doctorStatus) string {
	label := fmt.Sprintf("%-4s", clientStatusLabel(s))
	switch s {
	case doctorOK:
		return st.OK(label)
	case doctorWarn:
		return st.Warn(label)
	case doctorFail:
		return st.Fail(label)
	}
	return st.Muted(label)
}

// printDoctorClientHuman writes the "This machine" section: one line per check, why and next under problems.
func printDoctorClientHuman(w io.Writer, st clistyle.Styler, rep doctorClientReport) {
	_, _ = fmt.Fprintln(w, "This machine")
	problems := 0
	for _, c := range rep.Checks {
		line := fmt.Sprintf("  %s  %-11s %s", paintDoctorStatus(st, c.Status), c.Name, c.Message)
		if c.Detail != "" {
			line += " " + st.Muted("("+c.Detail+")")
		}
		_, _ = fmt.Fprintln(w, line)
		if c.Status == doctorWarn || c.Status == doctorFail || (c.Status == doctorSkipped && c.Why != "") {
			for _, l := range strings.Split(strings.TrimRight(errorTailLines(st, c.Why, c.Next), "\n"), "\n") {
				if l != "" {
					_, _ = fmt.Fprintln(w, "        "+l)
				}
			}
		}
		if c.Status == doctorWarn || c.Status == doctorFail {
			problems++
		}
	}
	switch problems {
	case 0:
		_, _ = fmt.Fprintln(w, "  "+st.OK("No problems found on this machine."))
	case 1:
		_, _ = fmt.Fprintln(w, "  1 problem found on this machine.")
	default:
		_, _ = fmt.Fprintf(w, "  %d problems found on this machine.\n", problems)
	}
}

func doctorClientDepsFromEnv(prog string, lookupEnv func(string) (string, bool)) doctorClientDeps {
	var systemProxy func() (string, error)
	if runtime.GOOS == "darwin" {
		systemProxy = func() (string, error) {
			out, err := exec.CommandContext(context.Background(), "scutil", "--proxy").Output()
			return string(out), err
		}
	}
	return doctorClientDeps{
		SystemProxy:  systemProxy,
		LookupEnv:    lookupEnv,
		Now:          time.Now,
		LookupIPAddr: net.DefaultResolver.LookupIPAddr,
		CLIVersion:   localVersionInfo().Version,
		RecordVersion: func(serverURL, ver string) {
			recordServerVersion(prog, serverURL, ver)
		},
		CachedServerVersion: func(serverURL string) string {
			dir, err := configDir(prog)
			if err != nil {
				return ""
			}
			return cliupdate.ServerVersionFor(dir, serverURL)
		},
	}
}

// doctorClientInputFromFlags resolves the target without prompting, unlike the API client builder.
func doctorClientInputFromFlags(prog, tokenFlag, apiURLFlag, profileFlag string, lookupEnv func(string) (string, bool)) doctorClientInput {
	profile := resolveProfile(profileFlag, lookupEnv)
	creds, _ := readCredentialsFile(prog, profile)
	return doctorClientInput{
		Prog: prog, Profile: profile, Creds: creds,
		APIURL: resolveAPIURL(apiURLFlag, lookupEnv, prog, profile),
		Token:  resolveToken(tokenFlag, lookupEnv, prog, profile),
	}
}

func doctorClientChecksOff(lookupEnv func(string) (string, bool)) bool {
	v, ok := lookupEnv(envDoctorClientChecks)
	return ok && (strings.EqualFold(v, "off") || strings.EqualFold(v, "0") || strings.EqualFold(v, "false"))
}

// runDoctorClient is "doctor client": only the checks for this machine, as a table or JSON.
func runDoctorClient(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "doctor client", "print the client checks as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, doctorUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	in := doctorClientInputFromFlags(prog, tokenFlag, apiURLFlag, profileFlag, lookupEnv)
	rep := runDoctorClientChecks(context.Background(), in, doctorClientDepsFromEnv(prog, lookupEnv))
	st := errorStyler(stdout, jsonOut)
	if err := renderResult(stdout, of.Format, of.Query, rep, func() { printDoctorClientHuman(stdout, st, rep) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !rep.OK {
		return exitUsage
	}
	return exitOK
}
