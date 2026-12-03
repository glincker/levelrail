package alerting

import (
	"testing"
	"time"
)

func TestShortLivedCertJudgedByRenewal(t *testing.T) {
	now := time.Now()
	const lifetime = 160 * time.Hour
	policy := CertExpiryPolicy{Enabled: true, LastResort: DefaultCertLastResortWindow, RenewRatio: DefaultCertRenewalRatio}
	cert := func(left time.Duration) CertInfo {
		nb, na := now.Add(left-lifetime), now.Add(left)
		return CertInfo{Domain: "203.0.113.7", NotBefore: nb, NotAfter: na, Status: shortCertStatus(nb, na, now)}
	}
	for name, tc := range map[string]struct {
		left    time.Duration
		status  string
		alerted bool
	}{
		"fresh":                     {150 * time.Hour, certStatusHealthy, false},
		"inside last resort window": {60 * time.Hour, certStatusHealthy, false},
		"renewal due, within grace": {50 * time.Hour, certStatusHealthy, false},
		"renewal overdue":           {40 * time.Hour, certStatusExpiringSoon, true},
		"expired":                   {-time.Hour, certStatusExpired, true},
	} {
		info := cert(tc.left)
		if info.Status != tc.status {
			t.Errorf("%s: status %s, want %s", name, info.Status, tc.status)
		}
		if _, alerted := policy.assess(info, now, DefaultCertRenewalStalledThreshold, true); alerted != tc.alerted {
			t.Errorf("%s: alerted %v, want %v", name, alerted, tc.alerted)
		}
	}
	policy.ACME = fixedACMEFailure("rate limited")
	if !policy.acmeFailingShortCert(cert(150 * time.Hour)) {
		t.Error("an ACME failure must alert on a healthy short lived certificate")
	}
	long := CertInfo{Domain: "levelrail.dev", NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(89 * 24 * time.Hour)}
	if policy.acmeFailingShortCert(long) || isShortLived(long.NotBefore, long.NotAfter) {
		t.Error("longer lived certificates keep the fixed windows")
	}
}

type fixedACMEFailure string

func (f fixedACMEFailure) ACMEFailing(string) (string, bool) { return string(f), true }
