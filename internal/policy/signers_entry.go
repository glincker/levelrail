package policy

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/url"
	"strings"
)

// Typed refusals for building a signer entry, so callers can map them to codes.
var (
	ErrSignerBadPEM         = errors.New("public key must be a PEM encoded PKIX public key")
	ErrSignerKeyUnsupported = errors.New("only ECDSA public keys can be trusted, the verifier does not check RSA or Ed25519 keys")
	ErrSignerTooBroad       = errors.New("keyless subject is too broad, name one exact identity")
	ErrSignerBadIssuer      = errors.New("keyless issuer must be an https URL")
	ErrSignerBadSubject     = errors.New("keyless subject must be one exact identity, patterns are not matched")
)

// SignerEntryFromPEM turns a PEM public key into a list entry and its fingerprint.
func SignerEntryFromPEM(data string) (entry, fingerprint string, err error) {
	// ref: bd988d94b972
	block, _ := pem.Decode([]byte(strings.TrimSpace(data)))
	if block == nil || block.Type != "PUBLIC KEY" {
		return "", "", ErrSignerBadPEM
	}
	k, perr := x509.ParsePKIXPublicKey(block.Bytes)
	if perr != nil {
		return "", "", ErrSignerBadPEM
	}
	switch k.(type) {
	case *ecdsa.PublicKey:
	case *rsa.PublicKey, ed25519.PublicKey:
		return "", "", ErrSignerKeyUnsupported
	default:
		return "", "", ErrSignerBadPEM
	}
	entry = signerKeyPrefix + base64.StdEncoding.EncodeToString(block.Bytes)
	s, err := ParseSigner(entry)
	if err != nil {
		return "", "", err
	}
	return entry, s.Fingerprint, nil
}

// SignerEntryKeyless builds a keyless entry after the checks the verifier relies on.
func SignerEntryKeyless(issuer, subject string) (string, error) {
	issuer, subject = strings.TrimSpace(issuer), strings.TrimSpace(subject)
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", ErrSignerBadIssuer
	}
	switch {
	case subject == "" || strings.Trim(subject, ".*+?^$|") == "":
		return "", ErrSignerTooBroad
	case strings.ContainsAny(subject, "|*?[]()\\^{}"):
		return "", ErrSignerBadSubject
	}
	entry := signerKeylessPrefix + issuer + "|" + subject
	if err := CheckSignerItem(entry); err != nil {
		return "", err
	}
	return entry, nil
}

// Kind names the entry type for display.
func (s Signer) Kind() string {
	if s.Key != nil {
		return "key"
	}
	return "keyless"
}
