package policy

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	signerKeyPrefix     = "key:"
	signerKeylessPrefix = "keyless:"
	maxSignerItemLen    = 512
)

// Signer is one entry of the trusted signer list: a public key, or a
// keyless identity pinned to its OIDC issuer. Both parts of a keyless
// signer are matched exactly, never by pattern.
type Signer struct {
	Key         *ecdsa.PublicKey
	Fingerprint string
	Issuer      string
	Identity    string
}

// Label is the stable name of the signer used in verdicts and audit rows.
func (s Signer) Label() string {
	if s.Key != nil {
		return signerKeyPrefix + s.Fingerprint
	}
	return signerKeylessPrefix + s.Issuer + "|" + s.Identity
}

// ParseSigner reads "key:<base64 PKIX DER ECDSA key>" or
// "keyless:<issuer url>|<identity>".
func ParseSigner(item string) (Signer, error) {
	item = strings.TrimSpace(item)
	if len(item) > maxSignerItemLen {
		return Signer{}, fmt.Errorf("signer entry is longer than %d characters", maxSignerItemLen)
	}
	if b64, ok := strings.CutPrefix(item, signerKeyPrefix); ok {
		der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
		if err != nil {
			return Signer{}, errors.New("key signer must be base64 encoded DER")
		}
		k, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			return Signer{}, fmt.Errorf("key signer: %w", err)
		}
		pub, ok := k.(*ecdsa.PublicKey)
		if !ok {
			return Signer{}, errors.New("only ECDSA public keys are supported")
		}
		sum := sha256.Sum256(der)
		return Signer{Key: pub, Fingerprint: hex.EncodeToString(sum[:])}, nil
	}
	if rest, ok := strings.CutPrefix(item, signerKeylessPrefix); ok {
		issuer, identity, found := strings.Cut(rest, "|")
		issuer, identity = strings.TrimSpace(issuer), strings.TrimSpace(identity)
		switch {
		case !found || identity == "":
			return Signer{}, errors.New("keyless signer must be keyless:<issuer>|<identity>")
		case !strings.HasPrefix(issuer, "https://"):
			return Signer{}, errors.New("keyless issuer must be an https URL")
		case strings.ContainsAny(identity, "*?[]()\\") && !strings.Contains(identity, "://"):
			return Signer{}, errors.New("keyless identity is matched exactly, patterns are not supported")
		}
		return Signer{Issuer: issuer, Identity: identity}, nil
	}
	return Signer{}, errors.New("signer must be a key or keyless entry")
}

// CheckSignerItem validates one trusted signer list entry on write.
func CheckSignerItem(item string) error {
	_, err := ParseSigner(item)
	return err
}

// ParseSigners parses a list, skipping nothing: one bad entry fails the
// whole list so a typo cannot silently shrink what is trusted.
func ParseSigners(items []string) ([]Signer, error) {
	out := make([]Signer, 0, len(items))
	for _, it := range items {
		s, err := ParseSigner(it)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}
