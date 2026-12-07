// Package edsig holds the stdlib-only parts of the installation signature:
// key ids, install id checks and domain separated verification, so offline
// verifiers need none of the server packages.
package edsig

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

// AnchorDomain is reserved for audit anchors; the generic path refuses it.
const AnchorDomain = "levelrail-audit-anchor-v1"

const keyIDHexChars = 16

// Errors a verifier can branch on.
var (
	ErrUnsigned     = errors.New("auditanchor: anchor carries no signature")
	ErrKeyMismatch  = errors.New("auditanchor: anchor was signed by another key")
	ErrBadSignature = errors.New("auditanchor: signature does not verify")
	ErrBadField     = errors.New("auditanchor: anchor field cannot be signed")
)

// ValidInstallID accepts exactly 32 lowercase hex characters.
func ValidInstallID(id string) bool {
	// ref: deba0c4fa5bd
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// FingerprintOf is the full SHA-256 of the public key, hex encoded.
func FingerprintOf(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])
}

// KeyIDOf is the short stable id of a public key.
func KeyIDOf(pub ed25519.PublicKey) string { return FingerprintOf(pub)[:keyIDHexChars] }

// DomainMessage builds domain, install id and body as newline separated lines.
// The anchor domain is refused so the generic path can never mint an anchor.
func DomainMessage(domain, installID string, body []byte) ([]byte, error) {
	if domain == "" || domain == AnchorDomain || strings.ContainsAny(domain, "\n\r") || !ValidInstallID(installID) {
		return nil, ErrBadField
	}
	return []byte(domain + "\n" + installID + "\n" + string(body)), nil
}

// VerifyDomain checks a domain signature against a published public key.
func VerifyDomain(pub ed25519.PublicKey, domain, keyID, installID string, body []byte, sig string) error {
	if sig == "" {
		return ErrUnsigned
	}
	if len(pub) != ed25519.PublicKeySize || keyID != KeyIDOf(pub) {
		return ErrKeyMismatch
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(sig)
	if err != nil {
		return ErrBadSignature
	}
	msg, err := DomainMessage(domain, installID, body)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, msg, raw) {
		return ErrBadSignature
	}
	return nil
}
