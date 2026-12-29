package monitor

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/kit/netguard"

	"github.com/glincker/levelrail/internal/probemark"
)

// Failure classes stored in Result.Reason.
const (
	ReasonTimeout       = "timeout"
	ReasonBlocked       = "blocked_address"
	ReasonConnect       = "connect_failed"
	ReasonStatus        = "status_mismatch"
	ReasonKeyword       = "keyword_missing"
	ReasonRedirects     = "redirect_limit"
	ReasonBadRequest    = "bad_request"
	ReasonSecretMissing = "secret_unavailable"
	ReasonCertInvalid   = "cert_invalid"
	ReasonCertExpired   = "cert_expired"
	ReasonCertWarn      = "cert_expiring"
	ReasonCertCritical  = "cert_expiring_critical"
	ReasonNoAnswer      = "no_answer"
	ReasonNoReply       = "no_reply"
)

// certVerdict reports whether a reason is a settled certificate finding rather than a flaky sample.
func certVerdict(reason string) bool {
	switch reason {
	case "", ReasonCertInvalid, ReasonCertExpired, ReasonCertWarn, ReasonCertCritical:
		return true
	}
	return false
}

var errTooManyRedirects = errors.New("monitor: too many redirects")

// Checker runs one probe. Every dial goes through the netguard address check.
type Checker struct {
	cfg      Config
	follow   *http.Client
	noFollow *http.Client
	dialer   *net.Dialer
	now      func() time.Time
	roots    *x509.CertPool
}

// NewChecker builds a Checker whose connections refuse internal addresses
// unless the netguard private opt-in env is set.
func NewChecker(cfg Config) *Checker {
	base := netguard.DefaultTrust.Wrap(netguard.NewClient())
	marked := probemark.Transport(base.Transport)
	return &Checker{
		cfg: cfg,
		follow: &http.Client{Transport: marked, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > cfg.MaxRedirects {
				return errTooManyRedirects
			}
			dropStoredHeaders(req, via[0], cfg.UserAgent)
			return nil
		}},
		noFollow: &http.Client{Transport: marked, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		dialer: &net.Dialer{Control: guardControl},
		now:    time.Now,
	}
}

type storedHeadersKey struct{}

// dropStoredHeaders keeps a monitor's header values on the origin they were entered for. The client
// copies custom headers to every hop, and Authorization and Cookie to subdomains and other ports.
func dropStoredHeaders(req, first *http.Request, userAgent string) {
	if sameOrigin(req.URL.String(), first.URL.String()) {
		return
	}
	names, _ := req.Context().Value(storedHeadersKey{}).([]string)
	for _, name := range names {
		req.Header.Del(name)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", userAgent)
	}
}

func guardControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	private := netguard.AllowPrivate()
	if err != nil || netguard.Refused(ap.Addr(), private) || !private && netguard.OwnAddressRefused(address) {
		return netguard.ErrBlockedAddress
	}
	return nil
}

// Check probes m once. headers holds resolved header values by canonical name.
func (c *Checker) Check(ctx context.Context, m Monitor, headers map[string]string) Result {
	ctx, cancel := context.WithTimeout(ctx, m.Timeout)
	defer cancel()
	start := c.now()
	res := Result{MonitorID: m.ID, At: start.Unix()}
	switch m.Kind {
	case KindTCP:
		c.checkTCP(ctx, m, &res)
	case KindTLS:
		c.checkTLS(ctx, m, &res)
	case KindDNS:
		c.checkDNS(ctx, m, &res)
	case KindPing:
		c.checkPing(ctx, m, &res)
	default:
		c.checkHTTP(ctx, m, headers, &res)
	}
	res.LatencyMS = int(c.now().Sub(start) / time.Millisecond)
	return res
}

func (c *Checker) checkTCP(ctx context.Context, m Monitor, res *Result) {
	conn, err := c.dialer.DialContext(ctx, "tcp", net.JoinHostPort(m.Spec.Host, strconv.Itoa(m.Spec.Port)))
	if err != nil {
		res.Reason = classify(err)
		return
	}
	_ = conn.Close()
	res.OK = true
}

// checkTLS verifies the chain normally, then reports days left. An invalid chain is a failure,
// never a skipped check. Code carries the whole days remaining.
func (c *Checker) checkTLS(ctx context.Context, m Monitor, res *Result) {
	conn, err := c.dialer.DialContext(ctx, "tcp", net.JoinHostPort(m.Spec.Host, strconv.Itoa(m.Spec.Port)))
	if err != nil {
		res.Reason = classify(err)
		return
	}
	defer func() { _ = conn.Close() }()
	roots := c.roots
	if roots == nil {
		roots = netguard.DefaultTrust.Roots()
	}
	tc := tls.Client(conn, &tls.Config{ServerName: m.Spec.Host, MinVersion: tls.VersionTLS12, RootCAs: roots})
	if err := tc.HandshakeContext(ctx); err != nil {
		res.Reason = classifyTLS(err)
		return
	}
	certs := tc.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		res.Reason = ReasonCertInvalid
		return
	}
	days := int(certs[0].NotAfter.Sub(c.now()) / (24 * time.Hour))
	res.Code = days
	warn, crit := c.cfg.TLSWarnDays, c.cfg.TLSCritDays
	if m.Spec.WarnDays > 0 {
		warn = m.Spec.WarnDays
	}
	if m.Spec.CritDays > 0 {
		crit = m.Spec.CritDays
	}
	switch {
	case days < crit:
		res.Reason = ReasonCertCritical
	case days < warn:
		res.OK, res.Degraded, res.Reason = true, true, ReasonCertWarn
	default:
		res.OK = true
	}
}

func classifyTLS(err error) string {
	var inv x509.CertificateInvalidError
	if errors.As(err, &inv) && inv.Reason == x509.Expired {
		return ReasonCertExpired
	}
	var ua x509.UnknownAuthorityError
	var host x509.HostnameError
	var ci x509.CertificateInvalidError
	if errors.As(err, &ua) || errors.As(err, &host) || errors.As(err, &ci) {
		return ReasonCertInvalid
	}
	return classify(err)
}

func (c *Checker) checkHTTP(ctx context.Context, m Monitor, headers map[string]string, res *Result) {
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	ctx = context.WithValue(ctx, storedHeadersKey{}, names)
	req, err := http.NewRequestWithContext(ctx, m.Spec.Method, m.Spec.URL, nil)
	if err != nil {
		res.Reason = ReasonBadRequest
		return
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := c.noFollow
	if m.Spec.FollowRedirects {
		client = c.follow
	}
	resp, err := client.Do(req)
	if err != nil {
		res.Reason = classify(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	res.Code = resp.StatusCode
	if !statusExpected(m.Spec.Expect, resp.StatusCode) {
		res.Reason = ReasonStatus
		return
	}
	if m.Spec.Contains != "" {
		body, err := io.ReadAll(io.LimitReader(resp.Body, int64(c.cfg.BodyMaxBytes)))
		if err != nil {
			res.Reason = classify(err)
			return
		}
		if !strings.Contains(string(body), m.Spec.Contains) {
			res.Reason = ReasonKeyword
			return
		}
	}
	res.OK = true
}

func statusExpected(ranges []StatusRange, code int) bool {
	for _, r := range ranges {
		if code >= r.Min && code <= r.Max {
			return true
		}
	}
	return false
}

func classify(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, netguard.ErrBlockedAddress):
		return ReasonBlocked
	case errors.Is(err, errTooManyRedirects):
		return ReasonRedirects
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return ReasonTimeout
	}
	return ReasonConnect
}

// ValidateTarget refuses, at configuration time, a target every probe would refuse.
func ValidateTarget(ctx context.Context, m Monitor) error {
	if m.Kind == KindHTTP {
		if err := netguard.ValidateURL(ctx, m.Spec.URL); err != nil {
			return fmt.Errorf("%w: url target refused: %s", ErrInvalid, err.Error())
		}
		return nil
	}
	h, private := strings.ToLower(m.Spec.Host), netguard.AllowPrivate()
	// KindTLS shares the host check with tcp.
	if addr, err := netip.ParseAddr(h); err == nil && netguard.Refused(addr, private) || h == "localhost" && !private {
		return fmt.Errorf("%w: host is an internal address", ErrInvalid)
	}
	return nil
}
