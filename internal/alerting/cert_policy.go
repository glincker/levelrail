package alerting

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// Defaults for the cert expiry policy, each overridable through the environment.
const (
	DefaultCertLastResortWindow = 72 * time.Hour
	DefaultCertReminderInterval = 24 * time.Hour
	// DefaultCertRenewalRatio mirrors the fraction of lifetime left at which the ingress renews.
	DefaultCertRenewalRatio = 1.0 / 3.0

	envCertLastResortHours  = "APP_ALERT_CERT_LAST_RESORT_HOURS"
	envCertReminderInterval = "APP_ALERT_CERT_REMINDER_INTERVAL"
	envCertRenewalRatio     = "APP_ALERT_CERT_RENEW_RATIO"
	envCertShortLifetime    = "APP_ALERT_CERT_SHORT_LIFETIME"

	// DefaultCertShortLifetime is the total lifetime under which a certificate is judged by its renewal point, not by fixed windows.
	DefaultCertShortLifetime = 10 * 24 * time.Hour
)

// Fix actions a cert alert can offer.
const (
	CertActionRenew = "renew"
	CertActionDNS   = "dns"
	// CertActionReplace is for certificates the platform cannot renew, such as an imported origin certificate.
	CertActionReplace = "replace"
)

// Failure kinds carried on the structured cert payload.
const (
	CertFailureRenewalFailing = "renewal_failing"
	CertFailureDNS            = "dns"
	CertFailureOther          = "other"
)

// CertExpiryPolicy decides which certificates a cert_expiry rule reports. The zero value keeps the legacy behavior of reporting every non-healthy certificate.
type CertExpiryPolicy struct {
	Enabled bool
	// Windows lists every enabled cert_expiry rule window so only the tightest matching one reports a certificate.
	Windows    []time.Duration
	LastResort time.Duration
	RenewRatio float64
	// ReminderInterval is the minimum gap between reminders for a still-firing rule.
	ReminderInterval time.Duration
	ACME             ACMEFailureSource
	// BaseURL is the instance's public dashboard address used for email deep links.
	BaseURL string
}

// CertFact is the structured form of one cert alert notice, used by the email and the Inbox card.
type CertFact struct {
	Domain   string
	Issuer   string
	DaysLeft int
	Reason   string
	Action   string
	// NotAfter and FailureKind feed CertPayload.
	NotAfter    time.Time
	FailureKind string
}

// CertPayload is the structured cert data stored beside an alert history entry so clients need not parse its text.
type CertPayload struct {
	Domain      string    `json:"domain"`
	Issuer      string    `json:"issuer,omitempty"`
	NotAfter    time.Time `json:"not_after"`
	DaysLeft    int       `json:"days_left"`
	FailureKind string    `json:"failure_kind"`
}

// Payload returns the structured form of the fact; an unset failure kind reads as other.
func (f CertFact) Payload() CertPayload {
	kind := f.FailureKind
	if kind == "" {
		kind = CertFailureOther
	}
	return CertPayload{Domain: f.Domain, Issuer: f.Issuer, NotAfter: f.NotAfter.UTC(), DaysLeft: f.DaysLeft, FailureKind: kind}
}

// CertPolicyFromEnv reads the policy tunables; invalid values keep the defaults.
func CertPolicyFromEnv(lookup func(string) string) CertExpiryPolicy {
	p := CertExpiryPolicy{
		Enabled: true, LastResort: DefaultCertLastResortWindow,
		RenewRatio: DefaultCertRenewalRatio, ReminderInterval: DefaultCertReminderInterval,
	}
	if h, err := strconv.ParseFloat(strings.TrimSpace(lookup(envCertLastResortHours)), 64); err == nil && h >= 0 {
		p.LastResort = time.Duration(h * float64(time.Hour))
	}
	if d, err := time.ParseDuration(strings.TrimSpace(lookup(envCertReminderInterval))); err == nil && d > 0 {
		p.ReminderInterval = d
	}
	if r, err := strconv.ParseFloat(strings.TrimSpace(lookup(envCertRenewalRatio)), 64); err == nil && r > 0 && r < 1 {
		p.RenewRatio = r
	}
	return p
}

// isShortLived reports a certificate whose whole lifetime is too short for the fixed warning windows.
func isShortLived(notBefore, notAfter time.Time) bool {
	limit := DefaultCertShortLifetime
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(envCertShortLifetime))); err == nil && d >= 0 {
		limit = d
	}
	lifetime := notAfter.Sub(notBefore)
	return lifetime > 0 && lifetime < limit
}

// overdueLead is the remaining time below which renewal counts as overdue. Grace is capped so it cannot swallow the renewal window.
func overdueLead(lifetime time.Duration, ratio float64, grace time.Duration) time.Duration {
	window := time.Duration(float64(lifetime) * ratio)
	return window - min(grace, window/2)
}

// CertRenewalOverdueLead is overdueLead with the configured renewal ratio and the default grace.
func CertRenewalOverdueLead(lifetime time.Duration) time.Duration {
	return overdueLead(lifetime, CertPolicyFromEnv(os.Getenv).RenewRatio, DefaultCertRenewalStalledThreshold)
}

// shortCertStatus is CertExpiryStatus for a short lived certificate.
func shortCertStatus(notBefore, notAfter, now time.Time) string {
	return CertExpiryStatus(notAfter, now, CertRenewalOverdueLead(notAfter.Sub(notBefore)))
}

// acmeFailingShortCert reports a renewable short lived certificate with a recorded ACME failure, which alerts even while its status is healthy.
func (p CertExpiryPolicy) acmeFailingShortCert(info CertInfo) bool {
	if !p.Enabled || p.ACME == nil || info.Internal || !isShortLived(info.NotBefore, info.NotAfter) {
		return false
	}
	_, failing := p.ACME.ACMEFailing(info.Domain)
	return failing
}

// tightest returns the smallest window the remaining time still falls inside.
func (p CertExpiryPolicy) tightest(left time.Duration) time.Duration {
	best := time.Duration(0)
	for _, w := range p.Windows {
		if left < w && (best == 0 || w < best) {
			best = w
		}
	}
	return best
}

// assess reports whether a human needs to act on info, and why.
func (p CertExpiryPolicy) assess(info CertInfo, now time.Time, grace time.Duration, stalled bool) (CertFact, bool) {
	left := info.NotAfter.Sub(now)
	fact := CertFact{Domain: info.Domain, Issuer: info.Issuer, DaysLeft: int(math.Floor(left.Hours() / 24)), Action: CertActionRenew, NotAfter: info.NotAfter, FailureKind: CertFailureOther}
	if info.Internal {
		return fact, false
	}
	if info.OriginCA {
		fact.Action = CertActionReplace
		fact.Reason = "This origin certificate is not renewed automatically. Issue a new one in the CDN dashboard and import it before it expires"
		return fact, true
	}
	if p.ACME != nil {
		if msg, failing := p.ACME.ACMEFailing(info.Domain); failing {
			fact.Reason = "Renewal is failing: " + msg
			fact.FailureKind = CertFailureRenewalFailing
			if looksLikeDNSFailure(msg) {
				fact.Action = CertActionDNS
				fact.FailureKind = CertFailureDNS
			}
			return fact, true
		}
	}
	if isShortLived(info.NotBefore, info.NotAfter) {
		if left > overdueLead(info.NotAfter.Sub(info.NotBefore), p.RenewRatio, grace) {
			return fact, false
		}
		fact.Reason = "Automatic renewal is overdue"
		return fact, true
	}
	switch {
	case left <= p.LastResort:
		fact.Reason = "The certificate is inside the last-resort window and has not been renewed"
	case stalled:
		fact.Reason = "Renewal appears stalled: the expiry date has not moved"
	default:
		lifetime := info.NotAfter.Sub(info.NotBefore)
		renewAt := info.NotAfter.Add(-time.Duration(float64(lifetime) * p.RenewRatio))
		if now.Before(renewAt.Add(grace)) {
			return fact, false
		}
		fact.Reason = "Automatic renewal is overdue"
	}
	return fact, true
}

func looksLikeDNSFailure(msg string) bool {
	m := strings.ToLower(msg)
	for _, k := range []string{"dns", "nxdomain", "no such host", "no valid a", "no valid aaaa", "resolve"} {
		if strings.Contains(m, k) {
			return true
		}
	}
	return false
}

// Notice renders the fact as the one-line notice shown in history, webhooks and the plain-text email.
func (f CertFact) Notice() string {
	when := fmt.Sprintf("expires in %d days", f.DaysLeft)
	switch {
	case f.DaysLeft < 0:
		when = "has expired"
	case f.DaysLeft == 0:
		when = "expires today"
	case f.DaysLeft == 1:
		when = "expires in 1 day"
	}
	issuer := f.Issuer
	if issuer == "" {
		issuer = "unknown"
	}
	return fmt.Sprintf("%s: %s (issuer %s). %s.", f.Domain, when, issuer, f.Reason)
}
