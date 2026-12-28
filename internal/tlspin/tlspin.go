// Package tlspin trusts one self signed certificate by its SHA-256 fingerprint.
package tlspin

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"strings"
)

// UntrustedError carries the fingerprint the server showed, so the owner can check and pin it.
type UntrustedError struct{ Fingerprint string }

func (e *UntrustedError) Error() string {
	// ref: 3c5cdcb01db3
	return "the certificate is not trusted, its SHA-256 fingerprint is " + e.Fingerprint
}

// Normalize accepts the colon form most consoles print.
func Normalize(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), ":", ""))
}

// Valid reports whether a normalized fingerprint is empty or a SHA-256 sum.
func Valid(fp string) bool {
	if fp == "" {
		return true
	}
	raw, err := hex.DecodeString(fp)
	return err == nil && len(raw) == sha256.Size
}

// CertFingerprint is the SHA-256 sum of a certificate, in the form Config accepts.
func CertFingerprint(c *x509.Certificate) string { return fingerprint(c) }

func fingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.Raw)
	return hex.EncodeToString(sum[:])
}

// Config verifies normally when pin is empty, else accepts only the certificate with that fingerprint.
func Config(pin string) *tls.Config {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if pin == "" {
		return cfg
	}
	cfg.InsecureSkipVerify = true //nolint:gosec // the pinned fingerprint below replaces chain verification
	cfg.VerifyConnection = func(s tls.ConnectionState) error {
		if len(s.PeerCertificates) == 0 {
			return errors.New("tlspin: no certificate")
		}
		if got := fingerprint(s.PeerCertificates[0]); got != pin {
			return &UntrustedError{Fingerprint: got}
		}
		return nil
	}
	return cfg
}

// Explain turns a failed normal verification into UntrustedError, and returns other errors as they are.
func Explain(err error) error {
	var cert *tls.CertificateVerificationError
	if errors.As(err, &cert) && len(cert.UnverifiedCertificates) > 0 {
		return &UntrustedError{Fingerprint: fingerprint(cert.UnverifiedCertificates[0])}
	}
	return err
}
