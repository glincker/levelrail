package mailcert

import (
	"crypto/x509"
	"encoding/pem"
	"path"
	"slices"
	"strings"
	"time"
)

// Stored is one certificate chain the control plane already holds. Its key is read only after it was chosen.
type Stored struct {
	StorageKey string
	ChainPEM   []byte
}

// StoredFor reports whether a certificate storage key holds the certificate of exactly host.
// A wildcard does not count: its key speaks for the whole domain and must not reach the mail volume.
func StoredFor(storageKey, host string) bool {
	// ref: 457dd2f6beab
	if host == "" || path.Ext(storageKey) != ".crt" {
		return false
	}
	return strings.TrimSuffix(path.Base(storageKey), ".crt") == host
}

// Choose picks the certificate for host that is valid now and lasts longest.
// trusted judges the issuer, so a rehearsal or internal one is never chosen.
func Choose(stored []Stored, host string, now time.Time, trusted func(issuerName, issuerOrg string) bool) (Stored, Info, bool) {
	var best Stored
	var info Info
	found := false
	for _, s := range stored {
		if !StoredFor(s.StorageKey, host) || strings.Contains(strings.ToLower(s.StorageKey), "staging") {
			continue
		}
		b, _ := pem.Decode(s.ChainPEM)
		if b == nil || b.Type != "CERTIFICATE" {
			continue
		}
		leaf, err := x509.ParseCertificate(b.Bytes)
		if err != nil || !onlyName(leaf, host) || now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
			continue
		}
		org := ""
		if len(leaf.Issuer.Organization) > 0 {
			org = leaf.Issuer.Organization[0]
		}
		d := describe(leaf)
		if d.SelfSigned || !trusted(leaf.Issuer.CommonName, org) {
			continue
		}
		if !found || d.NotAfter.After(info.NotAfter) {
			best, info, found = s, d, true
		}
	}
	return best, info, found
}

func onlyName(leaf *x509.Certificate, host string) bool {
	return leaf.VerifyHostname(host) == nil && !slices.ContainsFunc(leaf.DNSNames, func(n string) bool { return !strings.EqualFold(n, host) })
}

// Waiting reports whether until is still ahead. A wait longer than limit was stored by a wrong clock and does not count.
func Waiting(until, now time.Time, limit time.Duration) bool {
	return now.Before(until) && until.Sub(now) <= limit
}

// RetryWait doubles base for every failure after the first, up to limit.
func RetryWait(base, limit time.Duration, failures int) time.Duration {
	d := base
	for i := 1; i < failures && d < limit; i++ {
		d *= 2
	}
	return min(d, limit)
}

// Next is the time the window opens after t, or t itself when it is open.
func (w Window) Next(t time.Time) time.Time {
	if w.Contains(t) {
		return t
	}
	u := t.UTC()
	open := time.Date(u.Year(), u.Month(), u.Day(), w.start/60, w.start%60, 0, 0, time.UTC)
	if !open.After(u) {
		open = open.AddDate(0, 0, 1)
	}
	return open
}
